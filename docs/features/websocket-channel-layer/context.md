# WebSocket Channel Layer - Context & Decisions

**Last Updated:** 2026-05-31
**Current Phase:** Retrospective Documentation
**Status:** Documented (Existing Feature)

---

## Quick Status

**What's Done:**
- Feature fully implemented (existing code).
- Retrospective documentation created.

**What's Next:**
- Highest-priority fix: `channelToken` data race — add `sync.RWMutex` to `SetChannelToken` / `GetChannelToken` (`communicator/websocketchannel.go`).
- Second priority: add `defer` to `writeLock` in `SendMessage`.

**Blockers:**
- None.

---

## Key Files

- `websocketutil/websocketutil.go` — dial/close wrapper around gorilla/websocket
- `websocketutil/websocketutil_test.go` — tests
- `communicator/iwebsocketchannel.go` — `IWebSocketChannel` interface
- `communicator/websocketchannel.go` — `WebSocketChannel` implementation
- `communicator/websocketchannel_test.go` — integration tests with local WS server
- `communicator/mocks/IWebSocketChannel.go` — mockery-generated mock

---

## Important Decisions

**`atomic.Bool` for open state**: `isOpen` is read from three goroutines (read loop, ping loop, send path). Atomic bool is cheaper than a mutex for a single flag; TOCTOU windows are safe because gorilla returns an error on write-after-close.

**`CompareAndSwap` in `Close`**: prevents double-close races. `Close` is called from both the normal teardown path and error recovery in `datachannel`, making idempotency essential.

**Single `writeLock` for `SendMessage` and `ping`**: gorilla/websocket requires external write serialisation when multiple goroutines write to the same connection. The shared mutex covers both paths.

**`websocketutil` constructed inline**: `websocketchannel.go` calls `websocketutil.NewWebsocketUtil(logger, nil)` fresh on every `Open` and `Close`. This was inherited from the upstream fork and makes the dialer non-injectable.

---

## Gotchas & Learnings

- **`channelToken` data race**: `SetChannelToken` and `GetChannelToken` have no lock. `-race` will flag this. The reconnect path in `datachannel` calls `SetChannelToken` from a goroutine while reads can happen concurrently.
- **`SendMessage` missing `defer`**: `c.writeLock.Lock()` at line 71 has no `defer`. A panic in `WriteMessage` leaks the mutex. `ping()` uses `defer` correctly — fix `SendMessage` to match.
- **`ReadMessage` nil-error bug**: when the server sends an unexpected message type, the code does `fmt.Errorf("invalid message type: %w", err)` where `err` is `nil`. The resulting error string ends with `": <nil>"` and `errors.Is` will not match any sentinel.
- **Ping goroutine zombie**: after `Close()`, the ping goroutine sleeps up to 5 minutes before checking `isOpen` and exiting. A `Close()`+`Open()` cycle produces two briefly coexisting ping goroutines.
- **No graceful close**: `CloseConnection` calls `ws.Close()` directly (TCP RST). There is no RFC 6455 close handshake (`websocket.CloseMessage`).
- **No deadlines**: no `SetReadDeadline` or `SetWriteDeadline`. A stalled remote blocks the read goroutine indefinitely.

---

*This context file was created retrospectively by analyzing existing code.*
