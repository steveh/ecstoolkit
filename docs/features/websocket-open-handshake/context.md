# WebSocket Open Handshake - Context & Decisions

**Last Updated:** 2026-05-31
**Current Phase:** Retrospective Documentation
**Status:** Documented (Existing Feature)

---

## Quick Status

**What's Done:**
- Feature fully implemented (existing code)
- Retrospective documentation created

**What's Next:**
- Review for potential improvements (see implementation.md)

**Blockers:**
- None

---

## Key Files

- `service/service.go` — `OpenDataChannelInput` struct definition
- `datachannel/datachannel.go` — `open()`, `Open()`, `finalizeDataChannelHandshake()`, `reconnect()`
- `communicator/websocketchannel.go` — `WebSocketChannel.Open()`, `SendMessage`, ping loop
- `websocketutil/websocketutil.go` — gorilla dialer wrapper
- `version/version.go` — hardcoded `ClientVersion`
- `config/config.go` — `MessageSchemaVersion`, retry constants

---

## Important Decisions

- **Two-step open**: HTTP upgrade and JSON token send are separate calls; not atomic. Socket leaks if step 2 fails.
- **No HTTP headers on upgrade**: `nil` passed to `gorilla.Dial`; token is in the first WebSocket frame, not an HTTP header.
- **`RequestId` JSON tag**: Go field is `RequestID`, wire field is `"RequestId"` (lowercase `d`).
- **`DefaultDialer`**: No TLS/proxy/timeout customisation; not injectable from outside `WebSocketChannel`.

---

## Gotchas & Learnings

- `open()` does not clean up the socket if `finalizeDataChannelHandshake` fails after a successful `WebSocketChannel.Open()`. The socket stays open until `reconnect()` calls `Close()`.
- `retryCount` in `WebSocketChannel.ReadMessage` never resets on success — 4 prior errors + 1 more = hard failure, regardless of how many successful reads occurred in between.
- AWS SDK validation struct tags on `OpenDataChannelInput` are dead code in this library.
- `ClientVersion "1.3.0.0"` is a hardcoded source string; no build-time injection.

---

*This context file was created retrospectively by analyzing existing code.*
