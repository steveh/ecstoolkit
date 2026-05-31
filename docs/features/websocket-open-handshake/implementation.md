# WebSocket Open Handshake - Implementation Plan (Retrospective)

**Status:** Implemented (Documented Retrospectively)
**Originally Implemented:** Unknown
**Documented:** 2026-05-31
**Last Updated:** 2026-05-31

---

## Executive Summary

The WebSocket open handshake is the protocol boundary between the AWS SSM/ECS `StartSession` / `ExecuteCommand` token and a live, authenticated WebSocket data channel. It consists of two sequential steps: (1) HTTP→WebSocket upgrade using the `StreamUrl` from the AWS API response, and (2) sending an `OpenDataChannelInput` JSON frame containing the `TokenValue` over the freshly opened socket.

**Note:** This is a retrospective implementation plan created by analyzing the existing codebase. The feature has already been implemented.

---

## Goals

### Primary Goals
- Establish a raw WebSocket connection to the SSM messaging endpoint.
- Authenticate the channel by sending the session token as the first message.
- Feed into the `DataChannel` message pump and encryption handshake.

### Success Criteria
- [x] `StreamUrl` from AWS API used verbatim as the WebSocket dial URL
- [x] `OpenDataChannelInput` JSON frame sent as first text message after upgrade
- [x] Retry with exponential backoff (up to 5 attempts, 100–200 ms initial jitter, 5 s cap)
- [x] Reconnect path reuses the same two-step open via `reconnect()`
- [ ] `open()` cleans up socket on partial failure (upgrade success + handshake failure)
- [ ] Unit tests for `finalizeDataChannelHandshake` and `DataChannel.open`

---

## Current Architecture

### Key Components

| File | Role |
|------|------|
| `service/service.go` | Defines `OpenDataChannelInput` struct (22 lines, data-only) |
| `communicator/websocketchannel.go` | Transport: raw WebSocket upgrade, `SendMessage`, `ReadMessage`, ping loop |
| `websocketutil/websocketutil.go` | Wraps gorilla/websocket `DefaultDialer`; performs `Dial` |
| `datachannel/datachannel.go` | Protocol: two-step `open()`, retry loop, reconnect |
| `version/version.go` | Hardcoded `Version = "1.3.0.0"` sent as `ClientVersion` |
| `config/config.go` | Constants: `MessageSchemaVersion = "1.0"`, retry parameters, ping interval |
| `retry/retryer.go` | Exponential backoff used by initial open and reconnect |

### Data Flow

```
AWS API response (StreamUrl, TokenValue)
  │
  ├── StreamUrl ──► websocketchannel.Open()
  │                   └── websocketutil.OpenConnection(url)
  │                         └── gorilla dialer.Dial(url, nil)   ← HTTP→WS upgrade
  │
  └── TokenValue ──► datachannel.finalizeDataChannelHandshake(token)
                        └── json.Marshal(OpenDataChannelInput{…})
                              └── wsChannel.SendMessage(bytes, TextMessage)
```

### Integration Points

- **Called by:** `session.Session.OpenDataChannel` → `executor.Executor.initSession` → `ShellSession` / `PortForwardSession`
- **Calls into:** `DataChannel.listen` (message pump goroutine), `DataChannel.resendStreamDataMessageScheduler` (retransmit goroutine), `DataChannel.establishSessionType` (blocks for session-type negotiation)
- **Reconnect:** `DataChannel.reconnect` calls `Close()` then `open()` again; `refreshTokenHandler` fetches a fresh token via `ssm.ResumeSession` first

---

## Implementation Details

### Phase 1: Core Functionality (COMPLETED)

`DataChannel.Open` (`datachannel/datachannel.go:140-175`) orchestrates:

1. Register one-shot fallback session-type handler.
2. Attempt `open()`:
   - `wsChannel.Open()` → gorilla `DefaultDialer.Dial(streamURL, nil)`
   - `finalizeDataChannelHandshake(token)` → marshal + send `OpenDataChannelInput` as `TextMessage`
3. If step 2 fails, retry up to 5 times with exponential backoff (`openRetrier`).
4. Spawn `listen` and `resendStreamDataMessageScheduler` goroutines.
5. Block on `establishSessionType`.

### Phase 2: Reconnect (COMPLETED)

On read error inside `listen`, the reconnect path (`datachannel.go:386-442`):
1. Calls `refreshTokenHandler` (→ `ssm.ResumeSession`) to get a fresh `TokenValue`.
2. Calls `wsChannel.SetChannelToken(newToken)`.
3. Calls `reconnect()` → `Close()` + `open()` with `errorRetrier` (same config as initial open).

### Phase 3: Potential Improvements (NOT STARTED)

See Future Enhancements below.

---

## Key Technical Decisions

### Decision 1: Two-Step Open (Upgrade then JSON Handshake)
**Context:** AWS SSM protocol requires the token to be sent as the first WebSocket message, not in HTTP headers during upgrade.
**Implementation:** `wsChannel.Open()` performs the HTTP upgrade; `finalizeDataChannelHandshake()` sends the JSON body as a text frame.
**Trade-offs:** Clean separation of transport and protocol; but the two steps are not atomic — if step 2 fails after step 1 succeeds, the socket is left open until `reconnect()` calls `Close()`.

### Decision 2: `OpenDataChannelInput` Wire Shape
**Implementation:** Five fields marshalled to JSON: `MessageSchemaVersion` ("1.0"), `RequestId` (fresh UUID per call), `TokenValue` (from AWS), `ClientId` (UUID per session), `ClientVersion` (hardcoded "1.3.0.0"). Sent as a WebSocket text frame.
**Trade-offs:** Simple and stateless. `ClientVersion` being hardcoded risks silently sending a stale value after a library version bump.

### Decision 3: gorilla `DefaultDialer` With No Customisation
**Implementation:** `websocketutil.NewWebsocketUtil(logger, nil)` uses `websocket.DefaultDialer` and passes `nil` headers to `Dial`.
**Trade-offs:** Zero configuration overhead, but the dialer cannot be customised (TLS, proxy, timeout, `User-Agent`) by library consumers.

---

## Current State

### What's Working
- WebSocket upgrade and handshake are reliable in the happy path.
- Retry with jitter prevents thundering-herd on transient failures.
- Reconnect path correctly refreshes the token before re-dialing.
- Transport layer tested via `websocketchannel_test.go` and `websocketutil_test.go`.

### Known Issues
- `open()` does not close the socket if `finalizeDataChannelHandshake` fails after a successful `Open()`.
- `ReadMessage` retry counter (`retryCount`) never resets on success — after 4 errors, the next single error causes a hard failure.

### Technical Debt
- `OpenDataChannelInput` validation tags (`min:"1"`, `required:"true"`) are dead code; nothing calls `Validate()`.
- `version.Version` is a hardcoded source string with no build-time injection.
- `startPings` goroutine has no context and cannot be interrupted mid-sleep (up to 5 minutes).
- `websocket.DefaultDialer` is a package-level global; no way to inject a custom dialer from outside `WebSocketChannel`.
- No HTTP `User-Agent` header sent during upgrade.

---

## Future Enhancements

### High Priority
- [ ] Add unit tests for `finalizeDataChannelHandshake`: verify JSON shape, token threading, `TextMessage` type, UUID population
- [ ] Add unit test for `DataChannel.open`: verify two-step sequencing and retry behaviour
- [ ] Fix `open()` atomicity: close socket in `open()` if `finalizeDataChannelHandshake` fails

### Medium Priority
- [ ] Fix `retryCount` reset bug in `WebSocketChannel.ReadMessage`
- [ ] Inject `ClientVersion` via build-time `-ldflags` rather than hardcoding
- [ ] Expose dialer configuration in `WebSocketChannel` constructor so library consumers can set TLS, proxy, and timeout

### Low Priority / Nice to Have
- [ ] Add `User-Agent` header in `OpenConnection` for server-side correlation
- [ ] Remove dead AWS SDK validation struct tags from `OpenDataChannelInput`
- [ ] Add context-based cancellation to `startPings` goroutine

---

## Testing

### Current Coverage
- `communicator/websocketchannel_test.go`: `Open`/`Close`, `SendMessage`, `ReadMessage`, concurrent sends, token get/set — uses real `httptest.Server`
- `websocketutil/websocketutil_test.go`: `OpenConnection` happy path, invalid URL, `CloseConnection`
- No test exercises `finalizeDataChannelHandshake`, `DataChannel.open`, or `DataChannel.reconnect`

### Testing Gaps
- `finalizeDataChannelHandshake`: JSON wire shape, token field, `TextMessage` type
- `DataChannel.open`: two-step sequencing, partial failure cleanup
- `DataChannel.Open` retry path: initial-open failure falls through to `openRetrier`
- `DataChannel.reconnect`: close-then-reopen sequencing
- `listen` reconnect path: `refreshTokenHandler` → `SetChannelToken` → `reconnect`

---

## Documentation

### Current Documentation
- None beyond code comments.

### Documentation Needs
- This file.
- Inline comments on `open()` explaining the two-step atomicity assumption.

---

## Dependencies

### External Dependencies
- `github.com/gorilla/websocket` — `DefaultDialer`, `Conn`, message type constants
- `github.com/aws/aws-sdk-go-v2/aws` — `aws.String` pointer helper
- `github.com/google/uuid` — UUID generation for `RequestId` and `ClientId`
- `encoding/json` (stdlib) — marshalling `OpenDataChannelInput`

### Internal Dependencies
- `config/config.go` — `MessageSchemaVersion`, retry parameters
- `version/version.go` — `ClientVersion` string
- `retry/retryer.go` — exponential backoff
- `communicator/websocketchannel.go` — transport
- `service/service.go` — `OpenDataChannelInput` struct

---

## Notes

**Discovered Information:**
- JSON field name is `"RequestId"` (lowercase `d`) not `"RequestID"` — the Go struct tag overrides the field name.
- `OpenDataChannelInput` AWS SDK struct tags (`min:`, `required:`, `type:`) are not validated by this codebase.
- The gorilla `DefaultDialer` is used with no customisation; `nil` headers are passed to `Dial`.
- `ClientVersion "1.3.0.0"` is a hardcoded string literal in `version/version.go`.

**Retrospective Assessment:**
- The two-step open is clean and correct in the happy path.
- The largest risk is the missing cleanup in `open()` on partial failure, and the missing tests for `finalizeDataChannelHandshake`.
- The `retryCount` reset bug in `ReadMessage` is a latent reliability issue worth fixing.

---

*This retrospective plan was created by analyzing existing code. Use `/start-feature websocket-open-handshake` to begin making improvements.*
