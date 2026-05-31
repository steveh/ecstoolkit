# WebSocket Channel Layer - Task Checklist

**Last Updated:** 2026-05-31
**Progress:** Complete (Existing Feature)

---

## Original Implementation (COMPLETED)

- [x] `websocketutil` gorilla/websocket dial/close wrapper
- [x] `WebSocketChannel` struct with atomic open state and write mutex
- [x] `Open`, `Close` (idempotent via CompareAndSwap), `SendMessage`, `ReadMessage`
- [x] Keepalive ping goroutine (`startPings`)
- [x] `IWebSocketChannel` interface
- [x] Mockery-generated `IWebSocketChannel` mock
- [x] Integration tests (open/close, text/binary read-write, read-after-close)
- [x] Retrospective documentation created

---

## Future Enhancements

See `implementation.md` Future Enhancements for full list. Highest priority:

- [ ] Fix `channelToken` data race: add `sync.RWMutex` to `SetChannelToken`/`GetChannelToken` (`websocketchannel.go`)
- [ ] Fix `SendMessage` to use `defer c.writeLock.Unlock()` (`websocketchannel.go:71`)
- [ ] Fix `ReadMessage` nil-error wrap on invalid message type (`websocketchannel.go:145`)
- [ ] Add `context.Context` to ping goroutine for immediate shutdown on `Close()`
- [ ] Store `IWebsocketUtil` as an injected field on `WebSocketChannel` (remove per-call allocation)

---

*This task file was created retrospectively. Add new tasks here when working on enhancements.*
