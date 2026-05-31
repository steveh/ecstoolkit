# WebSocket Open Handshake - Task Checklist

**Last Updated:** 2026-05-31
**Progress:** Complete (Existing Feature)

---

## Original Implementation (COMPLETED)

All original implementation tasks have been completed. This feature was documented retrospectively.

- [x] Core two-step open (WebSocket upgrade + `OpenDataChannelInput` handshake)
- [x] Exponential backoff retry on initial open failure
- [x] Reconnect path with token refresh via `ssm.ResumeSession`
- [x] Retrospective documentation created

---

## Future Enhancements

See `implementation.md` Phase 3 / Future Enhancements section for potential improvements.

Key items:
- [ ] Unit tests for `finalizeDataChannelHandshake` and `DataChannel.open`
- [ ] Fix `open()` atomicity: close socket if handshake send fails
- [ ] Fix `retryCount` reset bug in `WebSocketChannel.ReadMessage`
- [ ] Inject `ClientVersion` via build-time `-ldflags`
- [ ] Expose dialer configuration to library consumers

---

*This task file was created retrospectively. Add new tasks here when working on enhancements.*
