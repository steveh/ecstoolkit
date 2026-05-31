# Data Channel Streaming — Implementation Plan (Retrospective)

**Status:** Implemented (Documented Retrospectively)
**Originally Implemented:** Unknown
**Documented:** 2026-05-31
**Last Updated:** 2026-05-31

---

## Executive Summary

The data channel streaming layer is a reliable, ordered, encrypted messaging protocol layered on top of a WebSocket connection. It provides sequence numbering, ACK-based flow control, RTT-adaptive retransmission, an in-order delivery buffer, and a KMS-backed AES-256-GCM encryption handshake. It is the transport contract between the ecstoolkit client and the AWS SSM agent; all session types (interactive shell, port forwarding) run over it.

**Note:** This is a retrospective implementation plan created by analysing the existing codebase. The feature has already been implemented.

---

## Goals

### Primary Goals

- Deliver ordered messages reliably over an inherently unreliable WebSocket.
- Establish encrypted session keys via KMS at channel open.
- Negotiate session type (shell, port) as part of the handshake.
- Support transparent reconnection without resetting sequence counters.

### Success Criteria

- [x] Sequence numbering on outbound messages; in-order delivery on inbound
- [x] ACK-based outgoing window (capacity 10 000 messages)
- [x] Out-of-order incoming buffer (capacity 10 000) with auto-drain on gap fill
- [x] RTT-adaptive retransmission timeout (RFC 6298 adaptation, capped at 1 s)
- [x] KMS handshake: key generation, encryption challenge, HandshakeComplete signal
- [x] Session-type dispatch: Standard_Stream / InteractiveCommands / NonInteractiveCommands / Port
- [x] Legacy-agent fallback: first Output payload implies Standard_Stream
- [x] 26 unit tests covering all major protocol paths
- [ ] Deregister closure handlers reliably (reflect.ValueOf footgun)
- [ ] O(1) ACK removal from outgoing buffer (currently O(n) scan)
- [ ] Context-cancellable retransmission scheduler goroutine

---

## Current Architecture

### Key Components

| File | Role |
|------|------|
| `datachannel/datachannel.go` | Core struct; all protocol logic: open/reconnect, send/receive, handshake, ACK, retransmission, encryption dispatch |
| `datachannel/streaming.go` | `StreamingMessage` value type; handler function-type definitions |
| `datachannel/idatachannel.go` | `IDataChannel` interface; callback function-type aliases (`RefreshTokenHandler`, `TimeoutHandler`, etc.) |
| `datachannel/listmessagebuffer.go` | Thread-safe doubly-linked-list buffer for the outgoing ACK window |
| `datachannel/mapmessagebuffer.go` | Thread-safe map buffer for the out-of-order incoming hold |
| `datachannel/encryption.go` | `EncryptorBuilder` interface; `KMSEncryptorBuilder` concrete implementation |
| `datachannel/mocks/IDataChannel.go` | Mockery-generated mock of `IDataChannel` |
| `datachannel/streaming_test.go` | 26 unit tests |
| `config/config.go` | All tuning constants: timeouts, buffer sizes, RTT constants, plugin names |

### Data Flow

**Outbound (caller → WebSocket):**

```
Caller → SendInputDataMessage(payloadType, data)
  ├─ optionally encrypt (AES-256-GCM, if encryptionEnabled and payloadType=Output)
  ├─ stamp streamDataSequenceNumber (atomic, load-then-add)
  ├─ serialize to binary ClientMessage frame
  ├─ wsChannel.SendMessage(frame, BinaryMessage)
  └─ push frame into outgoingMessageBuffer (list, capacity 10 000)
```

**Inbound (WebSocket → caller):**

```
wsChannel.ReadMessage() → raw bytes
  └─ outputMessageHandler
       ├─ deserialize + validate
       ├─ in-order (seq == expected):
       │   ├─ PayloadType dispatch (HandshakeRequest / HandshakeComplete / EncChallengeRequest / data)
       │   ├─ send ACK
       │   └─ drain incomingMessageBuffer (fill gap)
       ├─ out-of-order (seq > expected, buffer not full):
       │   ├─ send ACK immediately
       │   └─ store in incomingMessageBuffer (map, keyed by seq)
       ├─ AcknowledgeMessage → remove from outgoingMessageBuffer + update RTT
       └─ ChannelClosedMessage → call stopHandler
```

### Integration Points

- **Depends on:** `communicator.IWebSocketChannel` (transport), `encryption.IEncrypter` (AES-256-GCM), `message` package (wire serialization), `service.OpenDataChannelInput` (handshake token), `config` (all tuning constants)
- **Consumed by:** `session.Session` — calls `Open`, `RegisterOutputStreamHandler`, `SendInputDataMessage`, `Close`
- **Mocked by:** `datachannel/mocks/IDataChannel.go` for use in session-level tests

---

## Implementation Details

### Phase 1: Core Protocol (COMPLETED)

Sequence numbering, ACK send/receive, outgoing message buffer with retransmission scheduler, in-order delivery with incoming reorder buffer. Wire format from `message` package.

### Phase 2: Encryption and Handshake (COMPLETED)

KMS-backed handshake at channel open: `HandshakeRequest` → `HandshakeResponse` → `EncChallengeRequest` → `EncChallengeResponse` → `HandshakeComplete`. All subsequent Output/StdErr/ExitCode payloads encrypted with AES-256-GCM split keys.

### Phase 3: Potential Improvements (NOT STARTED)

See Future Enhancements below.

---

## Key Technical Decisions

### Decision 1: Atomic Sequence Counters

**Context:** `streamDataSequenceNumber` and `expectedSequenceNumber` are `atomic.Int64`, never reset on reconnect.
**Implementation:** Load-then-Add on send; Add-then-drain on receive.
**Trade-offs:** Reconnects preserve shared stream state. Rollover at `math.MaxInt64` is not handled but is not a practical concern.

### Decision 2: Split Buffer Types

**Context:** Outgoing window needs O(1) front-peek and ordered eviction; incoming hold needs O(1) random access by sequence number.
**Implementation:** `ListMessageBuffer` (doubly-linked list) for outgoing; `MapMessageBuffer` (map[int64]) for incoming.
**Trade-offs:** `RemoveIf` on the list is O(n); a parallel `map[int64]*list.Element` index would give O(1) ACK removal but was not implemented.

### Decision 3: RTT-Adaptive RTO (RFC 6298)

**Context:** Fixed retransmission timeouts perform poorly across diverse network conditions.
**Implementation:** `SRTT`, `RTTVAR` updated per ACK; `RTO = SRTT + max(10ms, 4*RTTVAR)`, capped at 1 s.
**Trade-offs:** Initial `SRTT=100ms` is reasonable for AWS API endpoints. Cap at 1 s prevents excessive delay on fast links.

### Decision 4: KMS Split Key

**Context:** Client and agent each need an independent AES-256-GCM key direction to prevent replay.
**Implementation:** KMS `GenerateDataKey` returns 256-bit plaintext; first 128 bits = decryptionKey (agent→client), last 128 bits = encryptionKey (client→agent). The KMS ciphertext blob is returned to the agent in `HandshakeResponse`.
**Trade-offs:** Two distinct keys per direction; agent proves client holds plaintext via `EncChallengeRequest`/`EncChallengeResponse` before enabling encryption.

### Decision 5: Session-Type Normalisation

**Context:** SSM wire protocol uses three names for what is functionally one session type.
**Implementation:** `InteractiveCommands` and `NonInteractiveCommands` both map to `Standard_Stream` internally. Unknown values set `sessionType=""` and return `ErrUnknownSessionType`.
**Trade-offs:** Simplifies downstream dispatch. A future fourth session type requires only a new case in `ProcessSessionTypeHandshakeAction`.

---

## Current State

### What's Working

- Full ACK/retransmit protocol with RFC 6298 RTT adaptation
- KMS handshake including encryption challenge/response
- In-order delivery with out-of-order buffer drain
- Legacy-agent fallback (no handshake → Standard_Stream)
- 26 unit tests; mock generated for `IDataChannel`

### Known Issues

- `deregisterOutputStreamHandler` uses `reflect.ValueOf(...).Pointer()` — registered closures cannot be reliably deregistered (`datachannel.go`)
- Buffered messages replayed through `processBufferedMessage` skip `Validate()` (`datachannel.go`)
- `ForcePushBack` silently evicts the oldest unacked message when the outgoing buffer reaches capacity — no back-pressure or explicit error
- `newline → carriage-return` translation hardcoded in `SendInputDataMessage` (`[]byte{10}` → `[]byte{13}`) is a shell-session concern leaking into the transport layer

### Technical Debt

- `outgoingMessageBuffer.RemoveIf` O(n) scan on every ACK; add a `map[int64]*list.Element` index for O(1) removal
- Retransmission scheduler goroutine has no context cancellation; `Close()` does not stop it cleanly
- Head-of-line blocking in scheduler: only `Front()` checked per tick; burst of unacked messages means later entries are never retried until the front is resolved
- `isSessionTypeSet` channel is buffered-1; a double-write (reconnect + late handshake) would block the writing goroutine

---

## Future Enhancements

### High Priority

- [ ] Add `map[int64]*list.Element` index to `ListMessageBuffer` to make ACK removal O(1)
- [ ] Pass `context.Context` into retransmission scheduler goroutine; cancel on `Close()`
- [ ] Fix `processBufferedMessage` to call `Validate()` before processing replayed messages

### Medium Priority

- [ ] Remove newline→carriage-return translation from `SendInputDataMessage`; move to shell-session plugin
- [ ] Replace `reflect.ValueOf` handler deregistration with an opaque token/ID scheme
- [ ] Add test for `handleEncryptionChallengeRequest` directly
- [ ] Add test for retransmission scheduler reaching `ResendMaxAttempt`

### Low Priority

- [ ] Enforce `StreamDataPayloadSize` chunking in `SendInputDataMessage` rather than relying on callers
- [ ] Handle `isSessionTypeSet` double-write safely (drain or use sync.Once)

---

## Testing

### Current Coverage

`datachannel/streaming_test.go` — 26 test functions covering: constructor, open/close/reconnect, handshake happy path, KMS+SessionType processing, ACK/retransmit scheduling, buffer capacity limits, in-order and out-of-order message handling, legacy-agent fallback, RTT formula, handler error propagation.

### Testing Gaps

- `handleEncryptionChallengeRequest` — no direct test
- `calculateRetransmissionTimeout` convergence over multiple calls
- `resendStreamDataMessageScheduler` reaching `ResendMaxAttempt` (timeout path)
- Concurrent access stress tests on both buffers
- `ForcePushBack` eviction path under concurrency

---

## Dependencies

### External Dependencies

- `github.com/aws/aws-sdk-go-v2/service/kms` — KMS key generation in `datachannel/encryption.go`
- `github.com/google/uuid` — message IDs

### Internal Dependencies

- `communicator.IWebSocketChannel` — raw WebSocket send/receive
- `encryption.IEncrypter` — AES-256-GCM encrypt/decrypt
- `message` — `ClientMessage` serialization/deserialization, all wire constants
- `config` — all protocol tuning constants
- `log` — structured logging via `ILog` interface

---

## Notes

**Discovered Information:**
- Both sequence counters are atomic and survive reconnects — the stream is stateful across WebSocket reconnections.
- The incoming reorder buffer sends an ACK immediately for out-of-order messages (before processing) to let the agent advance its window.
- The ACK for a default output message is withheld until `isSessionSpecificHandlerSet=true` — prevents the agent from advancing past data the session plugin is not yet ready to process.

**Retrospective Assessment:**
- Protocol design mirrors TCP's core mechanisms (sequence, ACK, RTT-adaptive RTO) adapted for a half-duplex request/response API.
- The O(n) `RemoveIf` is the most impactful correctness-adjacent performance issue under high throughput.
- The context-less retransmission goroutine is the most impactful clean-shutdown issue.

---

*This retrospective plan was created by analysing existing code. Use `/start-feature data-channel-streaming` to begin making improvements.*
