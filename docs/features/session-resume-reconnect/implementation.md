# Session Resume/Reconnect - Implementation Plan (Retrospective)

**Status:** Implemented (Documented Retrospectively)
**Originally Implemented:** Unknown
**Documented:** 2026-05-31
**Last Updated:** 2026-05-31

---

## Executive Summary

When the underlying WebSocket connection drops, the data channel transparently fetches a new SSM session token via `ResumeSession`, updates the channel token, and re-establishes the WebSocket connection — all without tearing down the `DataChannel` instance or losing message sequence state. A separate `TerminateSession` callback handles the case where the resend scheduler times out waiting for an ACK, signalling an unrecoverable session.

**Note:** This is a retrospective implementation plan created by analyzing the existing codebase. The feature has already been implemented.

---

## Goals

### Primary Goals
- Transparent WebSocket reconnection without losing message buffer or sequence state.
- Token refresh via SSM `ResumeSession` API on each reconnect attempt.
- Session termination via SSM `TerminateSession` API on resend timeout.

### Success Criteria
- [x] `DataChannel.Open` accepts `RefreshTokenHandler` and `TimeoutHandler` callbacks
- [x] `listen` goroutine retries (up to 5 attempts, exponential backoff) on `ReadMessage` error
- [x] Each retry calls `ResumeSession`, updates the channel token, and reconnects
- [x] `resendStreamDataMessageScheduler` signals timeout after 3000 unacknowledged retransmissions
- [x] `TerminateSession` is called on timeout and the session is torn down
- [ ] Errors from exhausted reconnect retries propagated back to the application
- [ ] `listen` goroutine invokes `stopHandler` on reconnect exhaustion
- [ ] `channelToken` field protected from concurrent access

---

## Current Architecture

### Key Components

| File | Role |
|---|---|
| `session/session.go` | Provides `getResumeSessionParams` (RefreshTokenHandler) and `TerminateSession` (TimeoutHandler) as method values |
| `datachannel/datachannel.go` | Owns the reconnect loop inside `listen`; calls the callbacks at the right moments |
| `datachannel/idatachannel.go` | Defines `RefreshTokenHandler` and `TimeoutHandler` function-type aliases |
| `communicator/websocketchannel.go` | Low-level WebSocket; owns `SetChannelToken`, `Open`, `Close` |
| `retry/retryer.go` | Exponential backoff; used for both initial open and reconnect retries |
| `config/config.go` | Retry constants: `DataChannelNumMaxRetries=5`, initial 100ms, max 5000ms |
| `executor/executor.go` | Wires `ssmClient` into `session.Session`; constructs the initial token |

### Data Flow

```
WebSocket disconnect (ReadMessage error)
  └─ listen: errorRetrier.Call()
       └─ refreshTokenHandler(ctx)           ← getResumeSessionParams(ctx)
            └─ ssmClient.ResumeSession(sessionID)   → new TokenValue
       └─ wsChannel.SetChannelToken(token)
       └─ c.reconnect()
            └─ c.Close()
            └─ c.open()
                 └─ wsChannel.Open()          → new WebSocket connection (same URL)
                 └─ finalizeDataChannelHandshake(token)
```

```
resendStreamDataMessageScheduler: ResendAttempt >= 3000
  └─ isStreamMessageResendTimeout <- true
       └─ establishSessionType: timeoutHandler(ctx)  ← TerminateSession(ctx)
            └─ ssmClient.TerminateSession(sessionID)
```

### Integration Points

- **session-lifecycle**: `Session.OpenDataChannel` is the registration site; it passes `getResumeSessionParams` and `TerminateSession` to `DataChannel.Open`.
- **data-channel-streaming**: The same `DataChannel` instance persists across reconnects; sequence numbers and message buffers are preserved.
- **websocket-open-handshake**: `finalizeDataChannelHandshake` is called on every `open()`, including after each reconnect.
- **kms-aes-gcm-encryption**: Encryption state is preserved across reconnect (keying material established during initial handshake is not re-negotiated).

---

## Implementation Details

### Phase 1: Core Functionality (COMPLETED)

Callback injection pattern: `DataChannel.Open` accepts two function-value parameters. `Session` provides them as method values, closing over `ssmClient` and `sessionID`. `DataChannel` stores them as local variables inside the `listen` and `establishSessionType` goroutines — no struct fields needed.

On any `ReadMessage` error (other than `io.EOF`), the `listen` loop calls `errorRetrier.Call`, which executes up to 5 attempts:
1. Call `refreshTokenHandler(ctx)` → SSM `ResumeSession`
2. `wsChannel.SetChannelToken(newToken)`
3. `c.reconnect()` → Close + open

### Phase 2: Timeout / Terminate Path (COMPLETED)

`resendStreamDataMessageScheduler` increments a counter every `ResendSleepInterval`. When the counter reaches 3000, it writes to `isStreamMessageResendTimeout`. `establishSessionType` selects on that channel and calls `timeoutHandler`, which calls SSM `TerminateSession`.

### Phase 3: Potential Improvements (NOT STARTED)

See Future Enhancements below.

---

## Key Technical Decisions

### Decision 1: Callback Injection (not interface embedding)
**Context:** `DataChannel` must not import the SSM SDK or know about `Session`.
**Implementation:** `RefreshTokenHandler` and `TimeoutHandler` are plain `func` type aliases; injected at `Open` call time.
**Trade-offs:** Clean decoupling; but errors from exhausted retries are not surfaced back to the caller.

### Decision 2: Preserve DataChannel Instance Across Reconnects
**Context:** Sequence numbers and outgoing buffers must survive a reconnect so in-flight messages can be retransmitted.
**Implementation:** Only `wsChannel` is closed and re-opened; the `DataChannel` struct, its buffers, and goroutines are unchanged.
**Trade-offs:** Correct for TCP-level drops; but if the SSM session itself expires, reconnect will fail and the error is only logged.

### Decision 3: URL Never Changes
**Context:** SSM MGS endpoints are per-region; session is identified by token, not URL.
**Implementation:** After reconnect the same URL is used; only `channelToken` changes.
**Trade-offs:** Correct for the current SSM protocol; limits reconnect to within the SSM session lifetime.

---

## Current State

### What's Working
- Transparent WebSocket reconnect with token refresh on read errors
- Up to 5 exponential-backoff retry attempts
- Session termination on resend timeout
- Message buffer and sequence state preserved across reconnects

### Known Issues

1. **`listen` errors silently dropped after reconnect exhaustion** (`datachannel.go:158–163`): When all retries fail, `listen` logs and exits but the application is never notified. `stopHandler` is not called.
2. **`channelToken` data race** (`websocketchannel.go:32`): `SetChannelToken` runs in the `listen` goroutine; `GetChannelToken` and the pinger run concurrently. No mutex.
3. **`openRetrier` calls `reconnect()` on initial open failure** (`datachannel.go:144`): `reconnect()` calls `Close()` before `Open()`. On first attempt the channel has never been opened; `Close()` is a no-op but logs a misleading warning.
4. **`getResumeSessionParams` returns `("", nil)` when `TokenValue` is nil** (`session.go:154`): Treated as `ErrTimedOut` in the retry loop, triggering retries that will all fail identically.
5. **`resendStreamDataMessageScheduler` ignores context cancellation** (`datachannel.go:587`): No `select` on `ctx.Done()`.
6. **`displayMessages` goroutine processes only one message** (`session.go:42`): Missing `for` loop; subsequent display messages are dropped.
7. **`startPings` goroutine not explicitly cancelled on `Close()`** (`websocketchannel.go:111`): Old goroutine exits when `isOpen` becomes false, but the transition races with the new goroutine from the next `Open()`.
8. **`stopHandler` not invoked on reconnect exhaustion**: Session subtypes (shell, port) are never notified via the stop handler when reconnect gives up.
9. **No test coverage for reconnect path**: `session_test.go` only covers `OpenDataChannel` happy path; no tests for `getResumeSessionParams`, `TerminateSession`, or the retry exhaustion path.

---

## Future Enhancements

### High Priority
- [ ] Propagate reconnect-exhaustion error back to the application (channel, context cancel, or callback)
- [ ] Call `stopHandler` when reconnect exhausts all retries
- [ ] Fix `channelToken` data race (add mutex to `WebSocketChannel`)
- [ ] Return explicit error from `getResumeSessionParams` when `TokenValue` is nil

### Medium Priority
- [ ] Fix `openRetrier` to call `open()` directly on first attempt, not `reconnect()`
- [ ] Add context cancellation check to `resendStreamDataMessageScheduler`
- [ ] Fix `displayMessages` goroutine to loop (missing `for`)
- [ ] Add tests for `getResumeSessionParams`, `TerminateSession`, and retry exhaustion

### Low Priority
- [ ] Consider passing a context-aware reconnect deadline to the `errorRetrier`
- [ ] Consider using a mutex-protected or atomic field for `startPings` cancellation

---

## Testing

### Current Coverage
- `session_test.go`: `OpenDataChannel` happy path via mock (`datachannel/mocks/IDataChannel.go`)
- No reconnect-path tests

### Testing Gaps
- `getResumeSessionParams` called on reconnect
- `TerminateSession` called on resend timeout
- `errorRetrier` exhaustion path
- Nil `TokenValue` from `ResumeSession`
- Concurrent access to `channelToken`

---

## Dependencies

### External Dependencies
- AWS SDK v2: `ssm.ResumeSession`, `ssm.TerminateSession`

### Internal Dependencies
- `retry/retryer.go` — exponential backoff for reconnect attempts
- `communicator/websocketchannel.go` — WebSocket lifecycle (`Open`, `Close`, `SetChannelToken`)
- `datachannel/datachannel.go` — hosts the reconnect loop
- `session/session.go` — provides the two callbacks
- `config/config.go` — retry constants

---

## Notes

**Discovered Information:**
- The `DataChannel` instance is intentionally preserved across reconnects to avoid losing sequence/buffer state.
- The URL never changes; only the token changes on reconnect. This bounds reconnect to within SSM session lifetime.
- `TerminateSession` is a last-resort path (resend timeout), not the normal disconnect path.

**Retrospective Assessment:**
- The callback injection pattern cleanly decouples `DataChannel` from the SSM SDK — well-designed for testability.
- The error propagation gap (exhausted retries silently dropped) is the most impactful issue for production use.
- The `channelToken` data race is a correctness bug that could cause intermittent failures under reconnect load.

---

*This retrospective plan was created by analyzing existing code. Use `/start-feature session-resume-reconnect` to begin making improvements.*
