# Session Lifecycle - Implementation Plan (Retrospective)

**Status:** Implemented (Documented Retrospectively)
**Originally Implemented:** Unknown
**Documented:** 2026-05-31
**Last Updated:** 2026-05-31

---

## Executive Summary

`session-lifecycle` is the orchestration layer that connects an AWS SSM/ECS session token (returned by `StartSession` or `ExecuteCommand`) to a running plugin I/O loop. It:

1. Opens a WebSocket data channel to the SSM streaming endpoint.
2. Performs the KMS encryption handshake and session-type negotiation.
3. Returns the session type string so the caller can construct the correct plugin.
4. Provides `ResumeSession` and `TerminateSession` callbacks for reconnect and timeout.
5. Proxies all data-channel operations (send, register handlers) to the plugin via `ISessionSupport`.

**Note:** This is a retrospective implementation plan created by analysing the existing codebase. The feature has already been implemented.

---

## Goals

### Primary Goals

- Wire AWS SSM API responses into the data-channel protocol.
- Expose a clean interface (`ISession`) for the top-level executor to drive.
- Define the plugin interfaces (`ISessionPlugin`, `ISessionTypeSupport`, `ISessionSubTypeSupport`) that all session types implement.
- Handle transparent WebSocket reconnection via `ResumeSession`.

### Success Criteria

- [x] `Session.OpenDataChannel` blocks until session type is negotiated and returns the type string.
- [x] `getResumeSessionParams` refreshes the token on reconnect via `ssm.ResumeSession`.
- [x] `TerminateSession` is called on stream timeout via the datachannel's timeout handler.
- [x] Compile-time interface assertion `var _ ISession = (*Session)(nil)` prevents interface drift.
- [x] Unit tests cover `OpenDataChannel` happy path (via mock `IDataChannel`).
- [ ] `TestOpenDataChannelWithError` actually tests an error path (see improvement #2).
- [ ] `getResumeSessionParams` and `TerminateSession` have dedicated unit tests.
- [ ] Generated mock for `ISession` and `ISessionPlugin` (consistent with `IDataChannel` mock).

---

## Current Architecture

```
Caller (executor.go)
  │  StartSession / ExecuteCommand → {SessionId, StreamUrl, TokenValue}
  ↓
session.Session                     session/session.go
  │  wraps IDataChannel
  │  provides ResumeSession / TerminateSession callbacks
  ↓
datachannel.DataChannel             datachannel/datachannel.go
  │  WebSocket connect → finalizeDataChannelHandshake
  │  → KMS handshake → session-type detection → returns sessionType string
  ↓
ISessionPlugin
  shellsession.ShellSession         session/shellsession/shellsession.go
  portsession.PortSession           session/portsession/portsession.go
```

### Key Components

| File | Role |
|---|---|
| `session/session.go` | `Session` struct; `OpenDataChannel`, `getResumeSessionParams`, `TerminateSession` |
| `session/isession.go` | `ISession` interface (composes `ISessionSubTypeSupport` + `ISessionTypeSupport`) |
| `session/isessiontypesupport.go` | Interface for session-type plugin needs (output handler, send, display, close) |
| `session/isessionsubtypesupport.go` | Interface for session sub-type plugin needs (send flag, agent version, target ID) |
| `session/isessionsupport.go` | Union interface `ISessionSupport` used by plugin constructors |
| `session/isessionplugin.go` | `ISessionPlugin` — what executor calls (`SetSessionHandlers`, `Stop`, `Name`) |
| `session/session_test.go` | Unit tests: `TestOpenDataChannel`, `TestOpenDataChannelWithError` |
| `session/sessionutil/controlsignals.go` | OS signal → byte mapping (SIGINT, SIGQUIT, SIGTSTP) |
| `session/sessionutil/displaymode.go` | Writes `ClientMessage.Payload` to `os.Stdout` |
| `session/sessionutil/listener.go` | Creates Unix domain socket listener (used by mux port forwarding) |
| `service/service.go` | `OpenDataChannelInput` DTO (the JSON body sent during WebSocket handshake) |

### Data Flow

```
executor.initSession(ctx, sess)
  └─ sess.OpenDataChannel(ctx)
       ├─ go: forward display messages from dataChannel.GetDisplayMessages() → stdout
       └─ dataChannel.Open(ctx,
              refreshTokenHandler = sess.getResumeSessionParams,
              timeoutHandler      = sess.TerminateSession)
            ├─ wsChannel.Open()                         [TCP+TLS connect to StreamUrl]
            └─ finalizeDataChannelHandshake(tokenValue)
                 [sends service.OpenDataChannelInput JSON as WebSocket TextMessage]
            ├─ go listen(ctx):  read frames → outputMessageHandler
            │    HandshakeRequest: KMS init + session-type detection
            │    HandshakeComplete: signals isSessionTypeSet
            │    AcknowledgeMessage: remove from outgoing buffer
            │    ChannelClosedMessage: call stopHandler
            │    on error: backoff retry → refreshTokenHandler → reconnect()
            └─ go resendScheduler: retransmit unacked frames; on exhaustion → TerminateSession

sessionType = dataChannel.Open result (e.g. "Standard_Stream" or "Port")

switch sessionType:
  "Standard_Stream" → shellsession.NewShellSession(logger, sess).SetSessionHandlers(ctx)
  "Port"            → portsession.NewPortSession(logger, sess).SetSessionHandlers(ctx)
```

### Integration Points

**Requires (inbound):**
- `*ssm.Client` — for `ResumeSession` and `TerminateSession` API calls
- Constructed `datachannel.IDataChannel` — already wired with StreamUrl + token
- Session ID string from `StartSession` / `ExecuteCommand`

**Provides (outbound):**
- `ISession` — the only interface the top-level executor sees
- `ISessionSupport` — what plugin constructors accept
- `ISessionPlugin` — what executor calls to run the I/O loop

---

## Implementation Details

### Phase 1: Core Functionality (COMPLETED)

- `Session` struct wraps `IDataChannel` + `*ssm.Client` + session/target IDs.
- `OpenDataChannel` launches display-message goroutine, delegates to `dataChannel.Open`.
- `getResumeSessionParams` calls `ssm.ResumeSession`, returns fresh token string (empty string → datachannel treats as `ErrTimedOut`).
- `TerminateSession` calls `ssm.TerminateSession`.
- All `ISessionTypeSupport` and `ISessionSubTypeSupport` methods proxy directly to `IDataChannel`.
- Interface hierarchy: `ISession > ISessionSubTypeSupport + ISessionTypeSupport`; `ISessionSupport` = union for plugins.
- `ISessionPlugin` defines the contract between executor and plugins.

### Phase 2: Utilities (COMPLETED)

- `sessionutil.DisplayMode` — writes payload bytes to `os.Stdout` for the display-message goroutine.
- `sessionutil.NewListener` — creates a Unix domain socket at an FNV-hashed path; used by `muxportforwarding.go`.
- `sessionutil.SessionExitCode` — OS signal constants for the control-signal forwarder in shell sessions.

### Phase 3: Potential Improvements (NOT STARTED)

See Future Enhancements section.

---

## Key Technical Decisions

### Decision 1: Callback injection for lifecycle hooks

**Context:** `DataChannel.Open` needs to call `ResumeSession` and `TerminateSession` without knowing about the `Session` struct.
**Implementation:** Accepts `RefreshTokenHandler` and `TimeoutHandler` as func-type arguments (`func(ctx) (string, error)` and `func(ctx) error`).
**Trade-offs:** Keeps data channel independently testable and avoids circular package dependency. The downside is that these function types must be understood by anyone reading `datachannel.go`.

### Decision 2: Session type resolved inside datachannel, not in session layer

**Context:** The session type string is determined during the SSM KMS handshake protocol, which is handled entirely inside `datachannel`.
**Implementation:** `DataChannel.Open` returns the session type string; executor does the `switch` to construct the plugin.
**Trade-offs:** Session layer stays thin. All protocol complexity lives in `datachannel`. The executor must know about all session types.

### Decision 3: Interface composition rather than a flat mega-interface

**Context:** Plugins need different subsets of session operations.
**Implementation:** `ISessionTypeSupport` (output/input/display/close) + `ISessionSubTypeSupport` (send flag, target ID, agent version, terminate) + `ISessionSupport` (union). Plugin constructors accept `ISessionSupport`.
**Trade-offs:** Fine-grained but adds interface count. Two methods (`SendInputDataMessage`, `GetAgentVersion`) appear in both sub-interfaces — see improvement #1.

### Decision 4: `firstMessageHandler` fallback for legacy agents

**Context:** Agents older than a certain version don't send a `HandshakeRequest` — they immediately stream output.
**Implementation:** A non-session-specific output handler is registered before `Open`; on first `Output` payload it force-sets `sessionType = ShellPluginName` and deregisters itself.
**Trade-offs:** Transparent backward compatibility. The edge case where the `displayMessages` channel is full can block the `listen` goroutine (see improvement #8).

---

## Current State

### What's Working

- Full session open, KMS handshake, session-type negotiation.
- Transparent WebSocket reconnection via `ResumeSession`.
- `TerminateSession` called on stream timeout.
- All plugin interfaces correctly proxy operations from the data channel.
- Compile-time interface assertions for `*Session`, `*ShellSession`, `*PortSession`.

### Known Issues

- `TestOpenDataChannelWithError` does not actually test an error path (mock returns `nil`).
- `OpenDataChannel` display-message goroutine has no cancellation loop and may block on early `Open` error.

### Technical Debt

- Duplicate methods across sub-interfaces (`SendInputDataMessage`, `GetAgentVersion`).
- No generated mocks for `ISession` or `ISessionPlugin`.
- `service/service.go` is a one-type package; the `OpenDataChannelInput` DTO could live in `datachannel`.
- `DisplayMode` always writes to `os.Stdout`; not injectable.

---

## Future Enhancements

### High Priority

- [ ] Fix `TestOpenDataChannelWithError` to inject a mock that returns an error and assert `require.Error`.
- [ ] Add unit tests for `getResumeSessionParams` (nil token case) and `TerminateSession`.
- [ ] Fix display-message goroutine in `OpenDataChannel`: add a `ctx.Done()` exit path and loop.

### Medium Priority

- [ ] Generate `ISession` and `ISessionPlugin` mocks via mockery, consistent with existing mock pattern.
- [ ] Remove duplicate methods from sub-interfaces: decide whether `SendInputDataMessage` / `GetAgentVersion` belong to `ISessionTypeSupport` or `ISessionSubTypeSupport`.
- [ ] Document the nil-token-to-`ErrTimedOut` convention in `getResumeSessionParams`.

### Low Priority

- [ ] Move `OpenDataChannelInput` DTO from `service/service.go` into `datachannel` to eliminate a one-type package.
- [ ] Make `DisplayMode` accept an `io.Writer` instead of hardcoding `os.Stdout`.
- [ ] Add comment on `firstMessageHandler` legacy path explaining the displayMessages channel capacity edge case.

---

## Testing

### Current Coverage

- `session/session_test.go`: `TestOpenDataChannel` (happy path), `TestOpenDataChannelWithError` (broken — does not test error).
- Plugin-level tests in `shellsession/shellsession_test.go`, `portsession/portsession_test.go`, `portsession/basicportforwarding_test.go`, `portsession/muxportforwarding_test.go`, `portsession/standardstreamforwarding_test.go`.

### Testing Gaps

- `getResumeSessionParams` (esp. nil-token path).
- `TerminateSession`.
- Display-message forwarding goroutine.
- All proxy methods on `Session` (`SendFlag`, `SendInputDataMessage`, etc.).
- `sessionutil.DisplayMode` output.
- `sessionutil.NewListener`.
- Actual error return from `OpenDataChannel`.

---

## Dependencies

### External Dependencies

- `github.com/aws/aws-sdk-go-v2/service/ssm` — `ResumeSession`, `TerminateSession`
- `golang.org/x/sync/errgroup` — used in plugin `SetSessionHandlers`

### Internal Dependencies

- `datachannel.IDataChannel` — the wrapped transport/protocol layer
- `message.ClientMessage` — the wire message type forwarded by display-message goroutine
- `config` — session type name constants (`ShellPluginName`, `PortPluginName`)
- `version` — agent version feature gating (used by `portsession`, not `session` itself)
- `retry` — exponential retrier used inside `datachannel.listen` (not in `session.go` directly)

---

## Notes

**Discovered Information:**
- `session.go` is intentionally thin — nearly all protocol logic lives in `datachannel.go`. `session.go` exists primarily to own the AWS SSM API calls and to expose the plugin interface hierarchy.
- The `ISessionSupport` union interface avoids requiring plugin constructors to accept two separate interface arguments, which would be awkward given that `Session` satisfies both halves.
- `service/service.go` is vestigial: it was likely the start of a broader service wrapper but was reduced to a single DTO.

**Retrospective Assessment:**
- The callback-injection pattern for lifecycle hooks is the cleanest aspect — it makes `datachannel` independently testable.
- The interface composition is sound but the duplicate-method problem across sub-interfaces is a maintenance hazard.
- Test coverage at the `session` layer is the weakest in the codebase given the layer's importance.

---

*This retrospective plan was created by analysing existing code. Use `/start-feature session-lifecycle` to begin making improvements.*
