# Data Channel Streaming — Context & Decisions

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

- `datachannel/datachannel.go` — core struct, all protocol logic
- `datachannel/streaming.go` — StreamingMessage type, handler aliases
- `datachannel/idatachannel.go` — IDataChannel interface
- `datachannel/listmessagebuffer.go` — outgoing ACK window (linked list)
- `datachannel/mapmessagebuffer.go` — incoming reorder hold (map)
- `datachannel/encryption.go` — EncryptorBuilder, KMSEncryptorBuilder
- `datachannel/streaming_test.go` — 26 unit tests
- `datachannel/mocks/IDataChannel.go` — generated mock
- `config/config.go` — all protocol tuning constants

---

## Important Decisions

- Sequence counters (`atomic.Int64`) are never reset on reconnect — stream state survives WebSocket reconnections.
- Split KMS key: 256-bit plaintext divided 128/128 for separate encrypt/decrypt directions.
- Separate buffer types: `ListMessageBuffer` for ordered outgoing window (O(1) front peek, O(n) remove-by-seq); `MapMessageBuffer` for random-access incoming reorder (O(1) by sequence number).
- ACK for out-of-order messages is sent immediately (before processing) to advance the agent's send window.
- ACK for default output is withheld until `isSessionSpecificHandlerSet=true`.

---

## Gotchas & Learnings

- `deregisterOutputStreamHandler` uses `reflect.ValueOf(...).Pointer()` — does not work for closures.
- `ForcePushBack` silently drops the oldest unacked message when the outgoing buffer is full — no back-pressure.
- Retransmission scheduler goroutine has no `context.Context`; it is not cancelled by `Close()`.
- `processBufferedMessage` skips `Validate()` on replayed messages.
- Newline→carriage-return translation (`[]byte{10}` → `[]byte{13}`) is hardcoded in `SendInputDataMessage` — a shell-session concern inside the transport layer.

---

*This context file was created retrospectively by analysing existing code.*
