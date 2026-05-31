# Message Wire Format - Implementation Plan (Retrospective)

**Status:** Implemented (Documented Retrospectively)
**Originally Implemented:** Unknown (forked from aws/session-manager-plugin)
**Documented:** 2026-05-31
**Last Updated:** 2026-05-31

---

## Executive Summary

The `message/` package implements the MGS (Managed Gateway Service) ClientMessage binary wire format used by the AWS SSM session protocol. It provides byte-level serialization/deserialization of a fixed 120-byte big-endian header followed by a variable-length payload, plus SHA-256 payload integrity verification and JSON-encoded handshake payload types for session establishment and KMS encryption negotiation.

**Note:** This is a retrospective implementation plan created by analyzing the existing codebase. The feature has already been implemented.

---

## Goals

### Primary Goals
- Binary encode/decode MGS ClientMessage frames with field-level error attribution.
- Define all message type and payload type constants used across the SSM protocol.
- Provide JSON-structured handshake payload types for session-type negotiation and KMS encryption.

### Success Criteria
- [x] Full serialize/deserialize round-trip preserving all 11 header fields.
- [x] SHA-256 payload digest computed on serialize, verified on deserialize.
- [x] Java-convention UUID byte order (LSB-first) correctly handled.
- [x] Sentinel error set with `%w` wrapping for `errors.Is` chain matching.
- [x] Handshake payload types (request, response, challenge, complete) defined.
- [x] IClientMessage interface enabling dependency injection and mocking.
- [x] Extensive test suite (1157 lines, table-driven, round-trip, every field).
- [ ] PayloadLength validated against actual payload length on deserialize (gap).
- [ ] SerializeClientMessage error paths return nil not `make([]byte, 1)`.
- [ ] Missing IClientMessage methods: EncryptionChallenge deserialization.

---

## Current Architecture

### Binary Wire Layout

All integers are big-endian. The fixed header is 116 bytes as counted by the `HeaderLength` field; the `PayloadLength` field adds 4 more bytes before the variable payload begins at offset 120.

| Field | Offset | Length | Type | Notes |
|---|---|---|---|---|
| HeaderLength | 0 | 4 | uint32 | Written as 116 (offset of PayloadLength, not 120) |
| MessageType | 4 | 32 | string | Null/space-padded to 32 bytes |
| SchemaVersion | 36 | 4 | uint32 | |
| CreatedDate | 40 | 8 | uint64 | Epoch milliseconds UTC |
| SequenceNumber | 48 | 8 | int64 | |
| Flags | 56 | 8 | uint64 | Bit 0 = SYN, Bit 1 = FIN |
| MessageID | 64 | 16 | uuid.UUID | Java byte order: LSB long first, then MSB long |
| PayloadDigest | 80 | 32 | []byte | SHA-256 of payload |
| PayloadType | 112 | 4 | uint32 | See PayloadType constants |
| PayloadLength | 116 | 4 | uint32 | Outside HL count |
| Payload | 120 | variable | []byte | |

### Key Components

| File | Role |
|---|---|
| `message/clientmessage.go` | `ClientMessage` struct; `Serialize`, `Deserialize`, `Validate` |
| `message/messageparser.go` | Sentinel errors; `SerializeClientMessageWithAcknowledgeContent` convenience constructor |
| `message/readers.go` | `GetString`, `GetBytes`, `GetInteger`, `GetLong`, `GetUUID` and variants |
| `message/writers.go` | `PutString`, `PutBytes`, `PutInteger`, `PutLong`, `PutUUID` and variants |
| `message/types.go` | All string and numeric constants; `AcknowledgeContent`, `ChannelClosed`, `SizeData` structs |
| `message/handshakemessage.go` | `HandshakeRequestPayload`, `HandshakeResponsePayload`, `EncryptionChallengeRequest/Response`, `HandshakeCompletePayload` |
| `message/iclientmessage.go` | `IClientMessage` interface (6 methods) |
| `message/messageparser_test.go` | 1157-line test suite (external `message_test` package) |

### Data Flow

1. Inbound (MGS → client): raw WebSocket bytes → `DeserializeClientMessage` → `Validate` → `MessageType` switch → deserialize payload to typed struct.
2. Outbound (client → MGS): populate `ClientMessage` fields → `SerializeClientMessage` (recomputes SHA-256 digest) → send bytes over WebSocket.
3. ACK shortcut: `SerializeClientMessageWithAcknowledgeContent` creates a complete serialized ACK frame in one call.

### Integration Points

`datachannel/datachannel.go` has four confirmed call sites:
- Line 707–714: inbound frame deserialize + validate.
- Line 673: ACK send via convenience constructor.
- Line 234: outbound data send via `SerializeClientMessage`.
- Line 1024: buffered out-of-order frame reassembly deserialize.

---

## Implementation Details

### Phase 1: Core Functionality (COMPLETED)

Binary header read/write primitives in `readers.go` and `writers.go`. All field types covered: strings (null/space-padded), byte slices, big-endian integers and longs, UUIDs in Java byte order. `ClientMessage` struct with `SerializeClientMessage` and `DeserializeClientMessage`. SHA-256 digest computed on serialize; verified on deserialize (skipped for zero-payload messages). Sentinel error set wrapping `fmt.Errorf("%w")`. `Validate` method with bypass for publication message types.

### Phase 2: Enhancements (COMPLETED)

Handshake payload types (`handshakemessage.go`): three-message exchange (HandshakeRequest → HandshakeResponse → HandshakeComplete) plus optional encryption challenge sub-protocol (EncChallengeRequest / EncChallengeResponse). `json.RawMessage` used for `ActionParameters` enabling deferred type dispatch on `ActionType`. `IClientMessage` interface for dependency injection. Convenience constructor `SerializeClientMessageWithAcknowledgeContent`.

### Phase 3: Potential Improvements (NOT STARTED)

See Future Enhancements section.

---

## Key Technical Decisions

### Decision 1: Byte-level I/O instead of `encoding/binary` struct scan
**Context:** The wire format has a 32-byte null/space-padded string field and a UUID in non-standard Java byte order, neither of which maps to `encoding/binary` fixed-size structs without a custom `BinaryUnmarshaler`.
**Implementation:** Each field has a dedicated `Get*`/`Put*` function in `readers.go` / `writers.go` that performs bounds checking and returns a wrapped sentinel error.
**Trade-offs:** Verbose but each field error is individually attributable; no reflection overhead.

### Decision 2: Java UUID byte order
**Context:** The upstream AWS SSM agent was written in Java and stores UUIDs as `(getLeastSignificantBits(), getMostSignificantBits())` — LSB 8 bytes first, then MSB 8 bytes. This is the inverse of the RFC 4122 canonical byte layout.
**Implementation:** `GetUUID` reads LSB long at `offset`, MSB long at `offset+8`, then concatenates as `MSB||LSB` into the 16-byte UUID. `PutUUID` inverts.
**Trade-offs:** Correct round-trip; would silently corrupt UUIDs if the convention were swapped.

### Decision 3: HeaderLength field semantics
**Context:** `HL` is written as 116 (the offset of `PayloadLength`), not 120 (the start of payload). The deserializer reads payload as `input[m.HeaderLength + ClientMessagePayloadLengthLength:]`.
**Implementation:** Matches the upstream AWS SSM agent convention.
**Trade-offs:** Counterintuitive — HL does not point to the start of payload data.

### Decision 4: Digest always recomputed on serialize
**Context:** The `PayloadDigest` field on the struct is ignored during `SerializeClientMessage`; the digest is always recomputed from `m.Payload`.
**Implementation:** `clientmessage.go:178–179`.
**Trade-offs:** Correct and safe; a manually-set `PayloadDigest` is silently discarded, but that is the desired behavior.

---

## Current State

### What's Working
- Full serialize/deserialize round-trip verified by `TestSerializeAndDeserializeClientMessage`.
- All 11 header fields correctly mapped with big-endian byte order.
- Java UUID convention correctly implemented and tested.
- SHA-256 payload integrity verification on inbound messages.
- Handshake payload types covering the full three-message exchange.
- `IClientMessage` interface in use throughout `datachannel/`.
- Comprehensive test suite covering all primitive functions and main paths.

### Known Issues
- `SerializeClientMessage` error paths return `make([]byte, 1)` instead of `nil` (`clientmessage.go:148,155,159,163,167,171,175,185,189,193,199`). Any caller that checks `len(result) > 0` before checking the error will be misled.
- `PayloadLength` not validated against `len(m.Payload)` after `DeserializeClientMessage`. A truncated input produces a short `Payload` silently.
- `HandshakeCompletePayload.HandshakeTimeToComplete` is `time.Duration` (nanoseconds), but the field name and AWS convention suggest milliseconds. If the agent sends milliseconds the value will be misinterpreted by a factor of 1,000,000.

### Technical Debt
- `IClientMessage` is missing `DeserializeEncryptionChallengeRequest`, `DeserializeEncryptionChallengeResponse`, and `SerializeHandshakeResponse` — these are handled ad-hoc in `datachannel/`.
- No `SerializeHandshakeResponse` or `SerializeEncryptionChallengeResponse` convenience constructors; those are assembled inline in `datachannel/encryption.go`.
- `PutString` pads with space (`0x20`) while other SSM clients may pad with null; `GetString` handles both.
- `GetUUID` error wrapping loses the underlying error from `GetLong` (`readers.go:121–136`).

---

## Future Enhancements

### High Priority
- [ ] Fix `SerializeClientMessage` error paths to return `nil` instead of `make([]byte, 1)`.
- [ ] Validate `PayloadLength == uint32(len(m.Payload))` after `DeserializeClientMessage`.
- [ ] Clarify `HandshakeCompletePayload.HandshakeTimeToComplete` units against the agent wire format.

### Medium Priority
- [ ] Add `DeserializeEncryptionChallengeRequest` and `DeserializeEncryptionChallengeResponse` to `IClientMessage` interface.
- [ ] Add convenience constructors for `HandshakeResponsePayload` and `EncryptionChallengeResponse` parallel to `SerializeClientMessageWithAcknowledgeContent`.
- [ ] Fix `GetUUID` to wrap underlying error from `GetLong`.

### Low Priority / Nice to Have
- [ ] Test `PausePublicationMessage` bypass in `Validate`.
- [ ] Test `GetUInteger` / `GetULong` negative-value guards (`ErrNegative` paths).
- [ ] Test `PutUUID` with `uuid.Nil` and out-of-bounds offset.
- [ ] Test `DeserializeClientMessage` with truncated input buffer.
- [ ] Test `EncryptionChallengeRequest` / `EncryptionChallengeResponse` structs.

---

## Testing

### Current Coverage
`message/messageparser_test.go` — 1157 lines, external `message_test` package. Table-driven tests with `testify`. Covers all `Get*`/`Put*` primitives, `Validate`, all `Deserialize*` methods, full serialize+deserialize round-trip with byte-level field verification, `SerializeClientMessageWithAcknowledgeContent` round-trip.

### Testing Gaps
- `PausePublicationMessage` `Validate` bypass.
- `GetUInteger` / `GetULong` `ErrNegative` paths.
- `PutUUID` `ErrNil` and out-of-bounds paths.
- `DeserializeClientMessage` with truncated input.
- `SerializeClientMessage` error paths (e.g. nil UUID triggering `ErrNil`).
- `EncryptionChallengeRequest` / `EncryptionChallengeResponse` structs.
- `KMSEncryptionRequest`, `SessionTypeRequest`, `HandshakeResponsePayload` direct JSON tests.
- `SizeData` struct.

---

## Documentation

### Current Documentation
- `doc.go` one-liner package comment.
- Field offset constants in `types.go` are self-documenting.
- No godoc examples.

### Documentation Needs
- Godoc example for `SerializeClientMessage` / `DeserializeClientMessage`.
- Comment explaining Java UUID byte-order convention at `GetUUID` / `PutUUID`.
- Comment clarifying `HeaderLength` field semantics.

---

## Dependencies

### External Dependencies
- `github.com/google/uuid` — UUID parsing and binary representation.
- `encoding/json` — handshake payload JSON encode/decode.
- `crypto/sha256` — payload digest.
- `encoding/binary` — big-endian integer conversion in readers/writers.

### Internal Dependencies
- None. `message/` is a leaf package; it imports no other `ecstoolkit` packages.

---

## Notes

**Discovered Information:**
- The non-standard UUID byte order is a Java interoperability artifact from the original AWS SSM agent.
- `HeaderLength` does not equal the actual header byte count (it is 116, not 120); this matches the upstream Java agent convention.
- `StartPublicationMessage` and `PausePublicationMessage` bypass all validation including digest — necessary because these control frames carry no payload and have zero `HeaderLength`.
- `datachannel/` has 4 confirmed call sites and uses `IClientMessage` throughout.

**Retrospective Assessment:**
- Byte-level I/O is verbose but produces precise error attribution per field — a reasonable trade-off for a binary protocol where debugging malformed frames matters.
- The test suite is thorough for the happy paths and main error paths; gaps are mostly in negative/edge cases that are unlikely in production but would catch regressions if added.
- The `HandshakeTimeToComplete` units ambiguity is the highest-risk latent bug.

---

*This retrospective plan was created by analyzing existing code. Use `/start-feature message-wire-format` to begin making improvements.*
