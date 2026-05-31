# ECS Executor Entrypoint - Implementation Plan (Retrospective)

**Status:** Implemented (Documented Retrospectively)
**Originally Implemented:** Unknown
**Documented:** 2026-05-31
**Last Updated:** 2026-05-31

---

## Executive Summary

`executor.Executor` is the top-level public API of the ecstoolkit library. It exposes two session types — interactive shell and port forwarding — over AWS SSM sessions attached to ECS tasks. It wires together five layers: AWS API clients → session → data channel → websocket communicator → session plugin.

**Note:** This is a retrospective implementation plan created by analysing the existing codebase. The feature has already been implemented.

---

## Goals

### Primary Goals

- Provide a single entry point (`NewFromConfig` / `NewExecutor`) that callers can use to start shell or port-forward sessions against ECS containers.
- Abstract the ECS `ExecuteCommand` / SSM `StartSession` API calls, the KMS encryption handshake, and the WebSocket data channel setup behind a simple Go API.

### Success Criteria

- [x] `NewFromConfig(cfg aws.Config, logger log.T) *Executor` builds all AWS clients and returns a ready executor.
- [x] `ShellSession(ctx, opts)` launches an interactive shell session via ECS `ExecuteCommand`.
- [x] `PortForwardSession(ctx, opts)` launches a port-forwarding session via SSM `StartSession` (supports both direct and remote-host variants).
- [x] Session type (shell vs port) is determined at runtime from the SSM agent handshake, not hardcoded.
- [x] KMS encryption is enabled when the agent requests it via the handshake.
- [x] Reconnect on WebSocket error via `ssm.ResumeSession` callback.
- [ ] Unit tests for `executor/executor.go`.
- [ ] `buildTargetID` lookup of `ContainerRuntimeID` built into executor (currently caller's responsibility).

---

## Current Architecture

### Key Components

| File | Role |
|---|---|
| `executor/executor.go` | Public API: `NewExecutor`, `NewFromConfig`, `ShellSession`, `PortForwardSession`, `newSession`, `initSession`, `buildTargetID` |
| `usage_test.go` | Non-runnable usage examples (root package) |
| `cluster/cluster.go` | Higher-level wrapper; resolves `ContainerRuntimeID` then calls executor |
| `session/session.go` | Session lifecycle: `OpenDataChannel`, `ResumeSession`, `TerminateSession` |
| `session/shellsession/shellsession.go` | Shell plugin: raw-mode stdin, terminal resize, OS signals |
| `session/portsession/portsession.go` | Port plugin: selects mux, basic, or standard-stream sub-type |
| `datachannel/datachannel.go` | Reliable messaging over WebSocket: sequence numbers, ACK, retransmit |
| `datachannel/encryption.go` | KMS encryptor builder |
| `communicator/websocketchannel.go` | WebSocket transport |
| `config/config.go` | Constants |

### Data Flow

```
Caller
  │
  ▼
executor.ShellSession / PortForwardSession
  │  AWS SDK: ecs.ExecuteCommand or ssm.StartSession
  │  → SessionId, StreamUrl, TokenValue
  ▼
executor.newSession
  │  WebSocketChannel (not yet open)
  │  KMSEncryptorBuilder (lazy)
  │  DataChannel
  │  Session (wraps DataChannel + ssm.Client)
  ▼
executor.initSession
  │  sess.OpenDataChannel(ctx)
  │    websocket.Open()
  │    finalizeDataChannelHandshake (token as text frame)
  │    goroutine: listen()
  │    goroutine: resendStreamDataMessageScheduler()
  │    blocks until agent HandshakeComplete
  │      KMSEncryption action → kms.GenerateDataKey
  │      SessionType action → sets c.sessionType
  │
  ├─ "Standard_Stream" → shellsession.NewShellSession
  │    SetSessionHandlers(ctx): stdin→Output msgs, resize→Size msgs, signals→Flag msgs
  │
  └─ "Port" → portsession.NewPortSession
       SetSessionHandlers(ctx): TCP forwarding via mux/basic/standard-stream
```

### Integration Points

- `ecs.Client` — `ExecuteCommand` (shell sessions)
- `ssm.Client` — `StartSession` (port sessions), `ResumeSession` (reconnect), `TerminateSession` (cleanup)
- `kms.Client` — `GenerateDataKey` (if agent requests KMS encryption)
- `cluster.Cluster` — calls executor after resolving `ContainerRuntimeID` from `DescribeTasks`

---

## Implementation Details

### Phase 1: Core Functionality (COMPLETED)

- `NewExecutor(ecsClient, kmsClient, ssmClient, logger)` — dependency-injection constructor.
- `NewFromConfig(cfg, logger)` — convenience constructor; builds all three AWS clients from `aws.Config`.
- `ShellSession` — calls `ecs.ExecuteCommand`, extracts SSM credentials, delegates to `newSession`/`initSession`.
- `PortForwardSession` — calls `ssm.StartSession` with document `AWS-StartPortForwardingSession` or `AWS-StartPortForwardingSessionToRemoteHost` (when `options.Host != ""`), delegates to `newSession`/`initSession`.
- `buildTargetID` — formats `ecs:<clusterName>_<taskID>_<containerRuntimeID>`; extracts task short ID from ARN (third segment of resource path).
- `newSession` — constructs the layered object graph (UUID client ID, WebSocketChannel, KMSEncryptorBuilder, DataChannel, Session).
- `initSession` — opens data channel, blocks on handshake, dispatches to shell or port plugin, blocks on `SetSessionHandlers`.

### Phase 2: Enhancements (COMPLETED)

- `RetryMaxAttempts = 10` set on each `ExecuteCommand` / `StartSession` call (executor.go:107, 140).
- `net.ErrClosed` from `SetSessionHandlers` silently swallowed as clean exit (executor.go:224).
- SSM document selection for remote-host port forwarding (executor.go:88–91).

### Phase 3: Potential Improvements (NOT STARTED)

See Future Enhancements below.

---

## Key Technical Decisions

### Decision 1: Session type determined at runtime from agent handshake

**Context:** The SSM agent sends a `SessionType` action during the `HandshakeRequest`, not in the API response. The executor cannot know it is a shell or port session until the handshake completes.
**Implementation:** `datachannel.go:334–348` normalises session-type strings and fires `isSessionTypeSet`. `initSession` (executor.go:210) switches on the returned string.
**Trade-offs:** Clean separation, but means the AWS API call must happen before the plugin is selected. Mismatch between `ShellSession` calling ECS and receiving a `Port` session type would yield `ErrInvalidSessionType`.

### Decision 2: Executor requires `ContainerRuntimeID` from caller

**Context:** The SSM target ID format (`ecs:<cluster>_<taskID>_<containerRuntimeID>`) requires the Docker runtime ID, which is not in the ARN. The cluster's `DescribeTasks` response contains it.
**Implementation:** `ShellSession` takes `ContainerRuntimeID` in `ShellSessionOptions`. `cluster.AttachShellSession` resolves it first.
**Trade-offs:** Raw executor users must call `DescribeTasks` themselves. The `cluster` package hides this. Two fields (`ContainerName` for `ExecuteCommand` and `ContainerRuntimeID` for target ID) must be kept consistent by the caller.

### Decision 3: Lazy KMS encryptor

**Context:** Not all agents request KMS encryption. Building the KMS key eagerly would incur unnecessary API calls.
**Implementation:** `KMSEncryptorBuilder` (encryption.go) is passed into the data channel and only called when the agent sends a `KMSEncryption` handshake action.
**Trade-offs:** Clean. The KMS client is always constructed (`NewFromConfig`) but never called unless needed.

---

## Current State

### What's Working

- Shell sessions to ECS containers via `ExecuteCommand`.
- Port forwarding (single-connection and mux) via `StartSession`.
- KMS encryption negotiated from agent handshake.
- WebSocket reconnect with `ResumeSession` token refresh.
- Agent-version-gated smux multiplexing for port sessions.
- `cluster` convenience wrapper resolving container runtime IDs.

### Known Issues

- `session.OpenDataChannel` display goroutine processes only one display message then exits (session.go:42–49 is `select`, not a loop). Subsequent display messages block the data channel message loop.
- `net.ErrClosed` silently swallowed — cannot distinguish clean close from unexpected disconnect.
- `displayMessages` channel capacity 1 (datachannel.go:111) can stall message processing if display goroutine is slow.
- No context propagation into WebSocket ping goroutine (`websocketchannel.go:111–113`).

### Technical Debt

- No unit tests for `executor/executor.go`. Integration-only coverage via `usage_test.go` (non-runnable examples).
- `deregisterOutputStreamHandler` uses `reflect.ValueOf(...).Pointer()` to compare function pointers (datachannel.go:616–625) — fragile.
- `ResendMaxAttempt = 3000` retransmit timeout: `isStreamMessageResendTimeout` channel (cap 1) is unread after session establishment, so timeout notification would silently drop (datachannel.go).
- Caller must pass both `ContainerName` (for `ExecuteCommand`) and `ContainerRuntimeID` (for target ID) and keep them consistent.

---

## Future Enhancements

### High Priority

- [ ] Add unit tests for `executor.go` using mocked ECS/SSM/KMS clients (inject via `NewExecutor`).
- [ ] Fix `OpenDataChannel` display goroutine to loop, not single-select (session.go:42–49).

### Medium Priority

- [ ] Resolve `ContainerRuntimeID` inside executor when only `ContainerName` is provided (call `ecs.DescribeTasks` internally).
- [ ] Distinguish `net.ErrClosed` from intentional close vs unexpected disconnect (executor.go:224).
- [ ] Propagate context into WebSocket ping goroutine.

### Low Priority

- [ ] Replace `reflect.ValueOf().Pointer()` handler deregistration with an opaque token pattern.
- [ ] Audit `isStreamMessageResendTimeout` for post-handshake timeout handling.

---

## Testing

### Current Coverage

- `usage_test.go` — non-runnable examples (`//nolint:testableexamples`), not executed in CI.
- Adjacent layers have tests: `session/session_test.go`, `session/shellsession/shellsession_test.go`, `session/portsession/*_test.go`, `datachannel/streaming_test.go`, `communicator/websocketchannel_test.go`.
- Mocks available: `datachannel/mocks/IDataChannel.go`, `communicator/mocks/IWebSocketChannel.go`, `encryption/mocks/`.

### Testing Gaps

- No unit tests for `executor/executor.go` itself.
- `NewExecutor` constructor accepts interfaces, making unit testing feasible without live AWS.
- `buildTargetID` is a pure function — trivial to unit test.
- `initSession` session-type dispatch is untested.

---

## Documentation

### Current Documentation

- `usage_test.go` serves as the canonical usage example.
- Interface godoc comments in `session/isession*.go`.

### Documentation Needs

- Godoc for `ShellSession`, `PortForwardSession`, `NewFromConfig`, `buildTargetID`.
- Sequence diagram of the handshake flow.

---

## Dependencies

### External Dependencies

- `github.com/aws/aws-sdk-go-v2/service/ecs` — `ExecuteCommand`
- `github.com/aws/aws-sdk-go-v2/service/ssm` — `StartSession`, `ResumeSession`, `TerminateSession`
- `github.com/aws/aws-sdk-go-v2/service/kms` — `GenerateDataKey` (conditional)
- `github.com/aws/aws-sdk-go-v2` — `aws.Config`

### Internal Dependencies

- `session` — session lifecycle
- `session/shellsession` — shell plugin
- `session/portsession` — port-forward plugin
- `datachannel` — reliable messaging + encryption handshake
- `communicator` — WebSocket transport
- `encryption` — KMS encryptor builder
- `version` — agent feature gating
- `config` — constants
- `log` — logger interface

---

## Notes

**Discovered Information:**
- `cluster.Cluster` is a higher-level wrapper around `executor.Executor`, not a peer layer. Callers who need container name → runtime ID resolution should use `cluster` rather than `executor` directly.
- The SSM document for port forwarding is selected by inspecting `options.Host` (executor.go:88–91). There is no validation that `Host` and `Port` are both set when using remote-host forwarding.
- `buildTargetID` extracts the task short ID from the third segment of the ARN resource path (after splitting on `/`). ARNs with fewer than three resource segments return an error.

**Retrospective Assessment:**
- The layered construction in `newSession` is clean and testable (all interfaces, injected constructors).
- The lack of unit tests for `executor.go` is the most significant gap; the interface seams to support mocking are already in place.
- The display-goroutine single-select bug (session.go) is a latent issue that would manifest as a hang when the agent sends more than one display message during session setup.

---

*This retrospective plan was created by analysing existing code. Use `/start-feature ecs-executor-entrypoint` to begin making improvements.*
