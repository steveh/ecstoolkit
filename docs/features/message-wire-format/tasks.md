# Message Wire Format - Task Checklist

**Last Updated:** 2026-05-31
**Progress:** Complete (Existing Feature)

---

## Original Implementation (COMPLETED)

All original implementation tasks have been completed. This feature was documented retrospectively.

- [x] Core binary serialize/deserialize (ClientMessage, readers, writers)
- [x] SHA-256 payload digest compute + verify
- [x] Java UUID byte-order convention implemented
- [x] All message type and payload type constants defined
- [x] Handshake payload types (request, response, challenge, complete)
- [x] IClientMessage interface
- [x] Sentinel error set with %w wrapping
- [x] Convenience constructor SerializeClientMessageWithAcknowledgeContent
- [x] Retrospective documentation created

---

## Future Enhancements

See `implementation.md` Phase 3 / Future Enhancements for full list. Highest priority:

- [ ] Fix `SerializeClientMessage` error paths to return `nil` not `make([]byte, 1)` (`clientmessage.go` ~10 error paths)
- [ ] Validate `PayloadLength == uint32(len(m.Payload))` after `DeserializeClientMessage`
- [ ] Clarify `HandshakeCompletePayload.HandshakeTimeToComplete` units (ns vs ms)
- [ ] Add `DeserializeEncryptionChallengeRequest/Response` to `IClientMessage`

---

*This task file was created retrospectively. Add new tasks here when working on enhancements.*
