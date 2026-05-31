# Agent Handshake Protocol - Implementation Plan (Retrospective)

**Status:** Implemented (Documented Retrospectively)
**Originally Implemented:** Unknown
**Documented:** 2026-05-31
**Last Updated:** 2026-05-31

---

## Executive Summary

The agent handshake protocol is the SSM application-level handshake that runs immediately after the WebSocket connection is established, before any stream data is exchanged. The agent sends a `HandshakeRequest` containing one or more action requests (`KMSEncryption`, `SessionType`, `EncryptionChallenge`). The client processes each action in order, negotiating an AES-256-GCM encryption key via KMS, determining the session type (shell vs port-forward), and proving key possession via a challenge-response round-trip. The client sends `HandshakeResponse`, optionally handles `EncChallengeRequest`, and finally receives `HandshakeComplete` from the agent, which unblocks the data stream.

This protocol gates all subsequent stream data. Until `HandshakeComplete` is received, `DataChannel.Open` blocks.

**Note:** This is a retrospective implementation plan created by analyzing the existing codebase. The feature has already been implemented.

---

## Goals

### Primary Goals
- Negotiate a per-session AES-256-GCM encryption key pair via AWS KMS
- Determine and communicate the session type (shell, port-forwarding, interactive commands)
- Prove client holds correct key material via challenge-response
- Block stream data delivery until handshake completes

### Success Criteria
- [x] `HandshakeRequest` deserialized and each action dispatched correctly
- [x] KMS data key generated, split into directional halves, encryptor built
- [x] Session type parsed and stored; `isSessionTypeSet` channel unblocked on `HandshakeComplete`
- [x] `HandshakeResponse` sent with per-action status
- [x] `EncChallengeRequest` handled: decrypt-then-re-encrypt round-trip
- [x] `HandshakeComplete` received and parsed; downstream unblocked
- [x] Legacy fallback path for agents that skip the handshake
- [ ] Dedicated unit tests for `handleHandshakeComplete` and `handleEncryptionChallengeRequest`
- [ ] Correct `ActionStatus` for unknown actions
- [ ] `KMSCipherTextHash` field populated or removed

---

## Current Architecture

### Key Components

| File | Role |
|---|---|
| `datachannel/datachannel.go` | All handshake dispatch and processing logic |
| `message/handshakemessage.go` | `HandshakeRequestPayload`, `HandshakeResponsePayload`, `KMSEncryptionRequest/Response`, `SessionTypeRequest`, `EncryptionChallengeRequest/Response` structs and `ActionType`/`ActionStatus` constants |
| `message/types.go` | `PayloadType` constants: 5=HandshakeRequest, 6=HandshakeResponse, 7=HandshakeComplete, 8=EncChallengeRequest, 9=EncChallengeResponse |
| `message/clientmessage.go` | `DeserializeHandshakeRequest` (line 235), `DeserializeHandshakeComplete` (line 249) |
| `datachannel/encryption.go` | `EncryptorBuilder` interface; `KMSEncryptorBuilder.Build` |
| `encryption/encrypter.go` | `Encrypter`: AES-256-GCM encrypt/decrypt; 64-byte key split |
| `encryption/kmsservice.go` | `KMSGenerateDataKey`: 64-byte GenerateDataKey call |
| `datachannel/streaming_test.go` | `TestHandshakeRequestHandler` covers the request path |

### Data Flow

```
Session.OpenDataChannel
  └─ DataChannel.Open
       ├─ register firstMessageHandler (legacy fallback)
       ├─ finalizeDataChannelHandshake  (WebSocket greeting — not SSM handshake)
       ├─ listen goroutine
       └─ establishSessionType (blocks on isSessionTypeSet ch)

listen goroutine receives PayloadType=5 (HandshakeRequest):
  └─ handleHandshakeRequestOutputMessage
       ├─ sendAcknowledgeMessage
       └─ handleHandshakeRequest
            ├─ for each RequestedClientAction:
            │    ├─ KMSEncryption  → ProcessKMSEncryptionHandshakeAction
            │    │    └─ encryptorBuilder.Build → KMS.GenerateDataKey (64 bytes)
            │    │         └─ split: bytes[0:32]=decryptionKey, bytes[32:64]=encryptionKey
            │    │         └─ c.encryption = IEncrypter; c.encryptionEnabled = true
            │    ├─ SessionType    → ProcessSessionTypeHandshakeAction
            │    │    └─ c.sessionType = canonical plugin name
            │    └─ unknown        → ActionStatus=0 (bug), ActionResult=Unsupported
            └─ sendHandshakeResponse (PayloadType=6, unencrypted)

listen goroutine receives PayloadType=8 (EncChallengeRequest) [optional]:
  └─ handleEncryptionChallengeRequestOutputMessage
       ├─ sendAcknowledgeMessage
       └─ handleEncryptionChallengeRequest
            ├─ json.Unmarshal payload → EncryptionChallengeRequest
            ├─ c.encryption.Decrypt(challenge)
            ├─ c.encryption.Encrypt(decrypted)
            └─ sendEncryptionChallengeResponse (PayloadType=9)

listen goroutine receives PayloadType=7 (HandshakeComplete):
  └─ handleHandshakeCompleteOutputMessage
       ├─ sendAcknowledgeMessage
       └─ handleHandshakeComplete
            ├─ DeserializeHandshakeComplete
            ├─ isSessionTypeSet <- (c.sessionType != "")
            └─ logs HandshakeTimeToComplete, CustomerMessage

establishSessionType unblocks → returns sessionType to Session.OpenDataChannel
```

### Integration Points

- **`service.OpenDataChannelInput`** — JSON WebSocket greeting sent by `finalizeDataChannelHandshake`; distinct from SSM handshake
- **`encryption.EncryptorBuilder`** — injected at `NewDataChannel`; replaced at runtime when KMS action processed
- **`encryption.KMSGenerateDataKey`** — direct AWS SDK call with no retry
- **`version.Version`** — included in `HandshakeResponsePayload.ClientVersion`
- **`config.ShellPluginName`, `PortPluginName`** — session-type canonicalisation
- **`session.Session`** — consumes return value of `Open` to instantiate the correct session plugin

---

## Implementation Details

### Phase 1: Core Functionality (COMPLETED)

- `handleHandshakeRequest` dispatches KMSEncryption and SessionType actions sequentially
- `handleHandshakeComplete` signals `isSessionTypeSet` to unblock `Open`
- `sendHandshakeResponse` reports per-action status back to agent
- Legacy `firstMessageHandler` provides fallback for agents that skip the handshake (PayloadType=Output on first message)

### Phase 2: Enhancements (COMPLETED)

- `handleEncryptionChallengeRequest` implements decrypt-re-encrypt challenge-response to prove key possession
- `sendEncryptionChallengeResponse` sends the re-encrypted challenge as PayloadType=9
- Handshake messages participate in the standard retransmission/ACK machinery (`outgoingMessageBuffer`)

### Phase 3: Potential Improvements (NOT STARTED)

See Future Enhancements below.

---

## Key Technical Decisions

### Decision 1: Channel-based Handshake Gate
**Context:** `Open` must block until session type is known before the caller can instantiate the correct session plugin.
**Implementation:** A buffered channel `isSessionTypeSet` (capacity 1, datachannel.go:109) is written exactly once by `handleHandshakeComplete`. `establishSessionType` blocks on it.
**Trade-offs:** Simple and race-free for the single-write case. Fragile if both `firstMessageHandler` and `handleHandshakeComplete` fire (second write blocks indefinitely).

### Decision 2: Acknowledge-before-Process
**Context:** Caller chose to acknowledge each handshake message before processing it.
**Implementation:** All three `handleXOutputMessage` wrappers call `sendAcknowledgeMessage` first (lines 912, 934, 948).
**Trade-offs:** Agent believes delivery succeeded even if client processing errors. On error the data channel is torn down, so this is not silent — but the agent and client may disagree about what was processed.

### Decision 3: 64-byte KMS Key Split
**Context:** Both parties need symmetric keys but each direction uses a different half to avoid key reuse.
**Implementation:** `KMSGenerateDataKey` requests 64 bytes. bytes[0:32] = decryptionKey (for data arriving from agent), bytes[32:64] = encryptionKey (for data sent to agent). `encrypter.go:120–123`.
**Trade-offs:** Clever but not documented in-code. The split direction (first half = decrypt, second = encrypt) must match the agent's expectation exactly.

### Decision 4: Error Accumulation vs Early Abort
**Context:** Multiple actions in one request — should one failure abort the rest?
**Implementation:** All actions always run. Errors are collected in `errorList` and returned in `HandshakeResponse.Errors`. Per-action `ActionStatus` is set to `Failed`.
**Trade-offs:** Gives the agent a complete picture of all failures. Means a KMS failure does not prevent session-type processing, which could cause confusing partial-success states.

---

## Current State

### What's Working
- KMS encryption negotiation, key split, encryptor construction
- Session-type parsing and dispatch to canonical plugin names
- Challenge-response round-trip
- HandshakeComplete unblocks `Open` correctly
- Legacy agent fallback via `firstMessageHandler`
- HandshakeResponse action status reporting

### Known Issues

1. **Unknown action sets wrong `ActionStatus`** (datachannel.go:789): `processedAction.ActionStatus` is never set in the `default` case — it defaults to `ActionStatus(0)`, which is not `Unsupported(3)`. Only `ActionResult` is set to `message.Unsupported`.

2. **`KMSCipherTextHash` never populated** (handshakemessage.go:39): `KMSEncryptionResponse.KMSCipherTextHash` is always nil; the field is dead code.

3. **`EncChallengeRequest` has no `PayloadType` guard**: `handleEncryptionChallengeRequest` (line 835) unmarshals directly from `clientMessage.Payload` with no `PayloadType` check, unlike `DeserializeHandshakeRequest` and `DeserializeHandshakeComplete`.

4. **`mocks.MockEncryptorBuilder` returns nil encryptor**: `encryption/mocks/mockencryptorbuilder.go:25` always returns `nil, nil`. Any test exercising KMS action via this mock will nil-panic at `c.encryption.GetEncryptedDataKey()` (line 769).

5. **No timeout on full handshake sequence**: If `HandshakeRequest` never arrives, or if `HandshakeComplete` is never sent after `HandshakeResponse` is acknowledged, `Open` blocks indefinitely (until context cancel or WebSocket disconnect).

### Technical Debt
- `handleHandshakeComplete` has no dedicated test
- `handleEncryptionChallengeRequest` has no test at all (zero coverage of the challenge-response path)
- No KMS retry logic — a transient KMS failure during session open is fatal
- `processBufferedMessage` does not re-dispatch handshake `PayloadType` values (would silently drop them if they arrived out of order)

---

## Future Enhancements

### High Priority
- [ ] Add test for `handleHandshakeComplete` (both `true` and `false` sends to `isSessionTypeSet`)
- [ ] Add test for `handleEncryptionChallengeRequest` (decrypt-re-encrypt round-trip with mock encrypter)
- [ ] Fix unknown-action `ActionStatus` to set `message.Unsupported` instead of leaving it zero (datachannel.go:789)
- [ ] Fix `mocks.MockEncryptorBuilder` to return a usable mock encryptor instead of nil

### Medium Priority
- [ ] Add `PayloadType` guard to `handleEncryptionChallengeRequest` (match the pattern in `DeserializeHandshakeRequest`)
- [ ] Add KMS retry (using the existing `retry` package) around `KMSGenerateDataKey`
- [ ] Add a per-handshake timeout (separate from the resend timeout) so stalled handshakes surface quickly

### Low Priority / Nice to Have
- [ ] Remove or populate `KMSCipherTextHash` field — document intent or delete dead code
- [ ] Document the 64-byte key split in code comments (which half is decryption vs encryption and why)
- [ ] Consider a `HandshakeEarlyAbort` option if KMS fails (rather than continuing to process remaining actions)

---

## Testing

### Current Coverage
- `TestHandshakeRequestHandler` (streaming_test.go:576): covers `handleHandshakeRequest` for KMSEncryption and SessionType actions via a hand-written `mockEncryptorBuilder` that captures args
- `messageparser_test.go:847,873`: tests `DeserializeHandshakeRequest` and `DeserializeHandshakeComplete` deserialization

### Testing Gaps
- `handleHandshakeComplete` — not tested
- `handleEncryptionChallengeRequest` / `sendEncryptionChallengeResponse` — not tested
- Error paths in `ProcessKMSEncryptionHandshakeAction` and `ProcessSessionTypeHandshakeAction`
- Unknown action dispatch default case
- Legacy `firstMessageHandler` path

---

## Documentation

### Current Documentation
- No in-code documentation of the overall handshake state machine
- Individual function names are self-documenting but the action dispatch order and key split rationale are not commented

### Documentation Needs
- Inline comment on the 64-byte key split (which half is decrypt vs encrypt, and why they differ)
- State machine diagram or comment block in `datachannel.go` describing the full handshake sequence

---

## Dependencies

### External Dependencies
- `github.com/aws/aws-sdk-go-v2/service/kms` — `GenerateDataKey` call in `kmsservice.go`
- `github.com/aws/aws-sdk-go-v2/config` — AWS config for KMS client construction

### Internal Dependencies
- `encryption` package — `IEncrypter`, `KMSEncryptorBuilder`, `KMSGenerateDataKey`
- `message` package — `DeserializeHandshakeRequest`, `DeserializeHandshakeComplete`, all handshake struct types
- `version` package — `version.Version` sent in `HandshakeResponsePayload.ClientVersion`
- `config` package — session type name constants

---

## Notes

**Discovered Information:**
- The `isSessionTypeSet` channel (capacity 1) is the single synchronisation point between the handshake goroutine and `Open`. There is no explicit `isHandshakeComplete` boolean.
- Handshake messages use the same `outgoingMessageBuffer` and sequence counter as data messages, so they participate in retransmission. This is correct but means a lost `HandshakeResponse` will be retransmitted automatically.
- The challenge-response sequence (PayloadType 8/9) is optional — the agent may skip it and go directly to `HandshakeComplete`. The code handles both paths.
- `firstMessageHandler` (legacy path) is registered before the WebSocket is opened, so it races with handshake message delivery. It deregisters itself immediately on first call.

**Retrospective Assessment:**
- The core protocol logic is correct and matches the SSM wire protocol.
- Test coverage for the complete path (challenge-response + HandshakeComplete) is the main gap.
- The unknown-action `ActionStatus` bug and the nil MockEncryptorBuilder are low-risk in production but will cause confusion and panics in future tests.

---

*This retrospective plan was created by analyzing existing code. Use `/start-feature agent-handshake-protocol` to begin making improvements.*
