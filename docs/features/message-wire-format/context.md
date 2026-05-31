# Message Wire Format - Context & Decisions

**Last Updated:** 2026-05-31
**Current Phase:** Retrospective Documentation
**Status:** Documented (Existing Feature)

---

## Quick Status

**What's Done:**
- Feature fully implemented (existing code, forked from aws/session-manager-plugin).
- Retrospective documentation created.

**What's Next:**
- Review Future Enhancements in `implementation.md` — highest-priority item is the `SerializeClientMessage` nil-vs-dummy-slice error return.

**Blockers:**
- None.

---

## Key Files

- `message/clientmessage.go` — `ClientMessage` struct; Serialize / Deserialize / Validate
- `message/messageparser.go` — Sentinel errors; `SerializeClientMessageWithAcknowledgeContent`
- `message/readers.go` — byte-level Get primitives (big-endian)
- `message/writers.go` — byte-level Put primitives (big-endian)
- `message/types.go` — all constants (offsets, message types, payload types) and payload structs
- `message/handshakemessage.go` — handshake and encryption challenge payload types
- `message/iclientmessage.go` — `IClientMessage` interface
- `message/messageparser_test.go` — 1157-line test suite

---

## Important Decisions

**Java UUID byte order**: UUIDs are stored as `(LSB-long, MSB-long)` — the Java `UUID.getLeastSignificantBits()` / `getMostSignificantBits()` convention. This is the inverse of RFC 4122 canonical layout. `GetUUID` / `PutUUID` in `readers.go` / `writers.go` handle this explicitly.

**HeaderLength semantics**: The `HL` field at offset 0 is written as 116 (the offset of `PayloadLength`), not 120 (the actual start of payload). Payload is read as `input[m.HeaderLength + 4:]`. This matches the upstream AWS SSM Java agent convention but is counterintuitive.

**Digest recomputed on every serialize**: `SerializeClientMessage` ignores the struct's `PayloadDigest` field and always recomputes SHA-256 from `m.Payload`. A manually set digest is silently discarded.

**Validation bypass for publication messages**: `StartPublicationMessage` and `PausePublicationMessage` skip all field validation (including digest) because they carry no payload and have zero `HeaderLength`.

---

## Gotchas & Learnings

- `SerializeClientMessage` error paths return `make([]byte, 1)` not `nil`. Always check the error return first, not `len(result)`.
- `PayloadLength` in the header is not validated against `len(m.Payload)` after deserialize. A truncated inbound frame will produce a short `Payload` without error.
- `HandshakeCompletePayload.HandshakeTimeToComplete` is typed as `time.Duration` (nanoseconds). The AWS agent sends this value in milliseconds. If the agent sends, say, 500ms, Go will interpret it as 500ns. Treat this field with caution.
- `PutString` pads with space (`0x20`); other SSM clients may send null-padded strings. `GetString` strips both.

---

*This context file was created retrospectively by analyzing existing code.*
