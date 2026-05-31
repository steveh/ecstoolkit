# WebSocket Channel Layer - Implementation Plan (Retrospective)

**Status:** Implemented (Documented Retrospectively)
**Originally Implemented:** Unknown (forked from aws/session-manager-plugin)
**Documented:** 2026-05-31
**Last Updated:** 2026-05-31

---

## Executive Summary

The websocket-channel-layer is the lowest-level transport in ecstoolkit. It consists of two packages: `websocketutil/` (a thin `gorilla/websocket` dial/close wrapper) and `communicator/` (a thread-safe `WebSocketChannel` struct with atomic open-state tracking, a write mutex, and a background keepalive ping goroutine). The `IWebSocketChannel` interface is what `datachannel/` depends on, enabling full mock injection in tests.

**Note:** This is a retrospective implementation plan created by analyzing the existing codebase. The feature has already been implemented.

---

## Goals

### Primary Goals
- Provide a thread-safe WebSocket connection abstraction for use by the data channel.
- Track open/closed state atomically to allow safe concurrent reads, writes, and closes.
- Keep the connection alive via periodic WebSocket pings.
- Expose an interface (`IWebSocketChannel`) enabling test injection without a live WebSocket server.

### Success Criteria
- [x] `Open` dials WebSocket, sets atomic open flag, starts ping goroutine.
- [x] `Close` uses `CompareAndSwap` — idempotent, no double-close.
- [x] `SendMessage` is write-locked; concurrent sends do not corrupt frames.
- [x] `ReadMessage` returns `ErrConnectionClosed` when channel is closed.
- [x] `IWebSocketChannel` interface with mockery-generated mock.
- [x] Tests for open/close, text and binary send/read, read-after-close.
- [ ] `channelToken` protected by a mutex (currently data race on read/write).
- [ ] `SendMessage` uses `defer` for `writeLock` (currently no defer — panic leaks lock).
- [ ] Ping goroutine has context-based shutdown (currently up to 5-minute lag after close).
- [ ] `ReadMessage` invalid-message-type error wraps nil (bug).
- [ ] `IWebsocketUtil` consumed via interface (currently dead interface declaration).

---

## Current Architecture

### Packages and Files

| File | Role |
|---|---|
| `websocketutil/websocketutil.go` | `IWebsocketUtil` interface; `WebsocketUtil` struct; `OpenConnection(url)`, `CloseConnection(ws)` |
| `websocketutil/websocketutil_test.go` | Tests for open, invalid URL, send, close |
| `communicator/iwebsocketchannel.go` | `IWebSocketChannel` interface (7 methods) |
| `communicator/websocketchannel.go` | `WebSocketChannel` struct; `Open`, `Close`, `ReadMessage`, `SendMessage`, `startPings`, `ping` |
| `communicator/websocketchannel_test.go` | Integration tests using a real local WebSocket test server |
| `communicator/mocks/IWebSocketChannel.go` | Mockery-generated mock of `IWebSocketChannel` |

### `IWebSocketChannel` Interface

```go
type IWebSocketChannel interface {
    Open() error
    Close() error
    ReadMessage() ([]byte, error)
    SendMessage(input []byte, inputType int) error
    GetChannelToken() string
    GetStreamURL() string
    SetChannelToken(channelToken string)
}
```

`IsOpen() bool` exists on the concrete `WebSocketChannel` but is not on the interface.

### `WebSocketChannel` Struct Fields

| Field | Type | Purpose |
|---|---|---|
| `channelURL` | `string` | WebSocket endpoint URL; immutable after construction |
| `isOpen` | `atomic.Bool` | Thread-safe open/closed flag |
| `writeLock` | `sync.Mutex` | Serialises all writes (SendMessage + ping) |
| `connection` | `*websocket.Conn` | gorilla connection; set in `Open()` |
| `channelToken` | `string` | Auth token; mutated by `SetChannelToken` **without a lock** |
| `logger` | `log.T` | slog-backed logger with subsystem tag |

### Key Flows

**Open:**
```
Open()
  → websocketutil.NewWebsocketUtil(logger, nil).OpenConnection(channelURL)
  → c.connection = conn
  → c.isOpen.Store(true)
  → go startPings(config.PingTimeInterval)   // 5-minute interval
```

**SendMessage:**
```
SendMessage(input, inputType)
  → guard: if !c.isOpen.Load() → ErrConnectionClosed
  → guard: if len(input) == 0  → ErrEmptyInput
  → c.writeLock.Lock()
  → c.connection.WriteMessage(inputType, input)
  → c.writeLock.Unlock()   // no defer — panic leaks lock
```

**ReadMessage:**
```
ReadMessage()
  → guard: if !c.isOpen.Load() → ErrConnectionClosed
  → retry loop (up to config.RetryAttempt = 5):
      c.connection.ReadMessage()
      on error: increment retry, continue
  → type check: must be TextMessage or BinaryMessage
      on invalid type: fmt.Errorf("invalid message type: %w", err)  // err is nil here — bug
  → return bytes
```

**Close:**
```
Close()
  → c.isOpen.CompareAndSwap(true, false)   // idempotent; logs warning if already false
  → websocketutil.NewWebsocketUtil(logger, nil).CloseConnection(c.connection)
      → ws.Close()   // TCP-level; no WebSocket close handshake
  // ping goroutine exits on next iteration (up to 5 min delay)
```

### Integration Points

`datachannel/datachannel.go` uses `IWebSocketChannel` at six sites:
- `Open()` — `datachannel.go:555` (initial connect and every reconnect)
- `ReadMessage()` — `datachannel.go:413` (blocking listen loop)
- `SendMessage()` — `datachannel.go:127` (all outbound frames, pass-through)
- `SetChannelToken(token)` — `datachannel.go:402` (reconnect token refresh)
- `Close()` — `datachannel.go:181`, `424`, `435` (channel teardown and error recovery)
- `GetStreamURL()` — `datachannel.go:179`, `545`, `548`, `631` (logging only)

---

## Implementation Details

### Phase 1: Core Functionality (COMPLETED)

`websocketutil` wrapper around `gorilla/websocket.Dialer`. `WebSocketChannel` with `Open`/`Close`/`ReadMessage`/`SendMessage`. `atomic.Bool` for open state. `sync.Mutex` write lock.

### Phase 2: Keepalive and Interface (COMPLETED)

Background ping goroutine (`startPings`). `IWebSocketChannel` interface. Mockery-generated mock. Retry loop in `ReadMessage`.

### Phase 3: Potential Improvements (NOT STARTED)

See Future Enhancements.

---

## Key Technical Decisions

### Decision 1: `atomic.Bool` for open state
**Context:** `isOpen` is read from multiple goroutines (read loop, ping loop, send path). An atomic is cheaper than a mutex for a single boolean.
**Trade-offs:** Leaves a TOCTOU window between `Load()` and the subsequent `WriteMessage`/`ReadMessage` call; gorilla handles the underlying race by returning an error, so the window degrades gracefully.

### Decision 2: `CompareAndSwap` in `Close`
Prevents double-close races correctly. The old code likely used a simple bool assignment; CAS is the right approach.

### Decision 3: Write mutex shared between `SendMessage` and `ping`
gorilla/websocket requires that writes from multiple goroutines be serialised. A single `writeLock` covers both the data path and the keepalive path.

### Decision 4: `websocketutil.NewWebsocketUtil` constructed inline on Open/Close
**Context:** The original fork likely had a simpler structure. The construction is cheap, but it makes the dialer non-injectable and the utility untestable in isolation from `WebSocketChannel`.

---

## Current State

### What's Working
- Thread-safe open/close with idempotent close via `CompareAndSwap`.
- Write-locked `SendMessage` and `ping` share the connection safely.
- Keepalive ping goroutine maintains the connection over idle periods.
- `IWebSocketChannel` fully mocked for datachannel tests.
- Tests cover main open/close, text/binary read-write, and read-after-close.

### Known Issues
- **`channelToken` data race**: `SetChannelToken` and `GetChannelToken` have no synchronisation; the reconnect path in `datachannel` calls both from different contexts. Detected by the race detector.
- **`SendMessage` missing `defer` for `writeLock`**: a panic inside `WriteMessage` leaks the mutex. `ping()` uses `defer` correctly; `SendMessage` does not.
- **`ReadMessage` nil-error wrap**: on invalid message type, `fmt.Errorf("invalid message type: %w", err)` wraps `nil` (the read succeeded). `errors.Is` on this error will not match any sentinel.
- **Ping goroutine max 5-minute zombie**: after `Close()`, the ping goroutine continues sleeping and only exits on its next wake cycle, up to 5 minutes later. A `Close()`+`Open()` cycle will briefly have two ping goroutines.

### Technical Debt
- `IWebsocketUtil` interface declared but never consumed via the interface — `websocketchannel.go` constructs the concrete type directly on every `Open`/`Close`.
- No graceful WebSocket close handshake (RFC 6455 close frame). Remote receives TCP RST.
- No read/write deadlines; a stalled remote blocks `ReadMessage` indefinitely.
- `Open()` is not safe for concurrent calls (connection assignment is not guarded).

---

## Future Enhancements

### High Priority
- [ ] Fix `channelToken` data race: add a `sync.RWMutex` protecting `channelToken` reads and writes.
- [ ] Fix `SendMessage` to use `defer c.writeLock.Unlock()` consistently with `ping()`.
- [ ] Fix `ReadMessage` invalid-message-type error: use `fmt.Errorf("invalid message type: %d", messageType)` (not `%w` of nil `err`).

### Medium Priority
- [ ] Add `context.Context` or `chan struct{}` to ping goroutine for immediate shutdown on `Close()`.
- [ ] Guard `Open()` against concurrent calls with `CompareAndSwap(false, true)`.
- [ ] Store `websocketutil.IWebsocketUtil` as a field on `WebSocketChannel` (inject at construction) to make the dialer mockable and remove per-call allocations.
- [ ] Add read/write deadlines via `SetReadDeadline`/`SetWriteDeadline`.

### Low Priority / Nice to Have
- [ ] Send RFC 6455 WebSocket close frame before `ws.Close()` in `CloseConnection`.
- [ ] Add `IsOpen()` to `IWebSocketChannel` interface (currently only on concrete type).
- [ ] Remove or implement the `IWebsocketUtil` interface (currently dead).
- [ ] Test: double-close idempotency, `SendMessage` on closed channel, retry exhaustion in `ReadMessage`, ping goroutine stop-on-close.

---

## Testing

### Current Coverage
`websocketutil/websocketutil_test.go` and `communicator/websocketchannel_test.go` both use real local WebSocket test servers. Covered: open/close, text and binary send/read, read-after-close, invalid URL.

### Testing Gaps
- `SendMessage` on closed channel (`ErrConnectionClosed`).
- `SendMessage` with empty input (`ErrEmptyInput`).
- `ReadMessage` retry exhaustion (reaching `config.RetryAttempt`).
- Invalid message type from server.
- Double-close idempotency.
- Concurrent `Open` calls (race condition on `c.connection`).
- Ping goroutine lifecycle (starts on `Open`, exits after `Close`).
- `channelToken` race detector pass (concurrent `GetChannelToken` + `SetChannelToken`).

---

## Documentation

### Current Documentation
- No package-level godoc in either package.
- Field names and method names are self-documenting.

### Documentation Needs
- Package-level comment on `communicator/` explaining the thread-safety model and keepalive behavior.
- Comment on `writeLock` explaining it covers both `SendMessage` and `ping`.

---

## Dependencies

### External Dependencies
- `github.com/gorilla/websocket` — underlying WebSocket connection.

### Internal Dependencies
- `config/` — `config.RetryAttempt`, `config.PingTimeInterval`.
- `log/` — `log.T` structured logger.
- Consumed by `datachannel/` via `IWebSocketChannel`.

---

## Notes

**Discovered Information:**
- `websocketutil.NewWebsocketUtil` is created fresh on every `Open` and `Close` call in `websocketchannel.go` — this is wasteful and makes the dialer non-injectable.
- The ping interval is 5 minutes (`config.PingTimeInterval`) — this is the only protection against silent connection drops on idle sessions.
- `gorilla/websocket` itself requires external write serialisation; the `writeLock` fulfils that requirement.

**Retrospective Assessment:**
- The `atomic.Bool` + `sync.Mutex` approach is sound for the concurrent access patterns in use.
- The `channelToken` data race is the most likely to be detected by `-race` in CI and should be fixed first.
- The missing `defer` in `SendMessage` is a correctness gap that is unlikely to trigger in practice (gorilla rarely panics) but is still wrong.

---

*This retrospective plan was created by analyzing existing code. Use `/start-feature websocket-channel-layer` to begin making improvements.*
