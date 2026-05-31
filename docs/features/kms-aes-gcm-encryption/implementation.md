# KMS AES-GCM Encryption - Implementation Plan (Retrospective)

**Status:** Implemented (Documented Retrospectively)
**Originally Implemented:** Unknown (forked from aws/session-manager-plugin)
**Documented:** 2026-05-31
**Last Updated:** 2026-05-31

---

## Executive Summary

The `encryption/` package implements per-session AES-256-GCM symmetric encryption for SSM data channel traffic. A 64-byte data key is generated via AWS KMS `GenerateDataKey`; the key is split into a 32-byte decryption half and a 32-byte encryption half, creating a directional key pair. Each `Encrypt` call prepends a 12-byte random nonce; `Decrypt` extracts and discards the nonce before authenticating and decrypting. The `EncryptorBuilder` pattern in `datachannel/encryption.go` decouples the `DataChannel` from the KMS client, enabling lazy key generation triggered only when the SSM agent requests encryption during the session handshake.

**Note:** This is a retrospective implementation plan created by analyzing the existing codebase. The feature has already been implemented.

---

## Goals

### Primary Goals
- Generate a per-session AES-256-GCM key via AWS KMS with session-scoped encryption context.
- Split the 64-byte key into send and receive halves, matching the AWS SSM agent's key convention.
- Provide nonce-prepend encrypt and nonce-extract decrypt suitable for the SSM data channel wire format.
- Enable dependency injection of the KMS call via the `EncryptorBuilder` pattern.

### Success Criteria
- [x] KMS `GenerateDataKey` called with 64-byte size and session-scoped encryption context.
- [x] Key split into `decryptionKey` (bytes 0–31) and `encryptionKey` (bytes 32–63).
- [x] AES-256-GCM encrypt produces `[12-byte nonce][ciphertext+16-byte tag]`.
- [x] AES-256-GCM decrypt consumes the same wire format.
- [x] `GetEncryptedDataKey` returns KMS `CiphertextBlob` for transmission to the agent.
- [x] `EncryptorBuilder` interface enables test injection without live KMS.
- [x] Mockery-generated `IEncrypter` mock for datachannel tests.
- [ ] Unit tests in `encryption/` package (none exist).
- [ ] Round-trip test: `Decrypt(Encrypt(x)) == x`.
- [ ] Decrypt guard against ciphertext shorter than 12 bytes (currently panics).
- [ ] `Encrypt` allocation logic corrected (wasted allocation + wrong output size).

---

## Current Architecture

### Key Components

| File | Role |
|---|---|
| `encryption/encrypter.go` | `IEncrypter` interface; `Encrypter` struct; `Encrypt`, `Decrypt`, `GetEncryptedDataKey`, `getAEAD`, `generateEncryptionKey` |
| `encryption/kmsservice.go` | `KMSGenerateDataKey(ctx, client, keyID, encryptionContext)` — thin wrapper around `kms.GenerateDataKey` |
| `encryption/mocks/IEncrypter.go` | Mockery-generated mock of `IEncrypter` |
| `encryption/mocks/mockencryptorbuilder.go` | Hand-written mock of `EncryptorBuilder` (returns pre-set `IEncrypter`) |
| `datachannel/encryption.go` | `EncryptorBuilder` interface; `KMSEncryptorBuilder` struct (production builder) |

### KMS Key Generation Flow

```
KMSEncryptorBuilder.Build(ctx, kmsKeyID, sessionID, targetID)
  → encryptionContext = {"aws:ssm:SessionId": sessionID, "aws:ssm:TargetId": targetID}
  → encryption.NewEncrypter(ctx, kmsClient, kmsKeyID, encryptionContext)
    → KMSGenerateDataKey(ctx, client, kmsKeyID, encryptionContext)
      → kms.GenerateDataKey(NumberOfBytes=64, EncryptionContext=...)
      → returns (PlaintextKey [64]byte, CiphertextBlob []byte)
    → decryptionKey = plainTextKey[0:32]
    → encryptionKey = plainTextKey[32:64]
    → cipherTextKey = CiphertextBlob
```

### AES-GCM Wire Format

```
Encrypt output:  [ 12-byte random nonce ][ AES-256-GCM ciphertext + 16-byte tag ]
Decrypt input:   same layout; nonce extracted from first 12 bytes
```

### Integration Points

`datachannel/datachannel.go` uses the encryptor at four sites:
1. **Handshake** (`datachannel.go:292–310`): `Build()` called when `KMSEncryption` action arrives in `HandshakeRequest`; `GetEncryptedDataKey()` placed in `HandshakeResponse`.
2. **Encryption challenge** (`datachannel.go:830–858`): agent's challenge is decrypted then re-encrypted to prove key possession.
3. **Send path** (`datachannel.go:213–218`): `Encrypt` applied to `Output` payloads when `encryptionEnabled`.
4. **Receive path** (`datachannel.go:963–972`, `1029–1035`): `Decrypt` applied to `Output`, `StdErr`, `ExitCode` payloads.

### Key Asymmetry

The 64-byte split creates directional keys:
- Client sends with `encryptionKey` (bytes 32–63).
- Client receives with `decryptionKey` (bytes 0–31).
- The agent holds the same 64 bytes (recovered via its own KMS `Decrypt` call on the `CiphertextBlob`) and uses the halves in the inverse assignment.

---

## Implementation Details

### Phase 1: Core Functionality (COMPLETED)

`IEncrypter` interface with `Encrypt`, `Decrypt`, `GetEncryptedDataKey`. `Encrypter` struct holding two 32-byte key slices and the KMS `CiphertextBlob`. `KMSGenerateDataKey` wrapper. `generateEncryptionKey` performing the split. AES-256-GCM via `crypto/cipher.NewGCM` with a 12-byte nonce from `crypto/rand`.

### Phase 2: Builder Pattern (COMPLETED)

`EncryptorBuilder` interface in `datachannel/encryption.go` enabling lazy KMS call during handshake. `KMSEncryptorBuilder` production implementation. `mockencryptorbuilder.go` for tests. Integration into `DataChannel` via `encryptorBuilder` field.

### Phase 3: Potential Improvements (NOT STARTED)

See Future Enhancements.

---

## Key Technical Decisions

### Decision 1: 64-byte key split into directional halves
**Context:** AWS SSM agent convention. Both parties call `GenerateDataKey`+`Decrypt` on the same `CiphertextBlob`, recovering the same 64 bytes, and invert the half assignment so each direction has a unique key.
**Implementation:** `encrypter.go:120–122`.
**Trade-offs:** Provides forward secrecy per-session; key split is implicit and undocumented in comments.

### Decision 2: EncryptorBuilder lazy injection
**Context:** `DataChannel` is constructed before the KMS key ID is known (it arrives in the handshake from the agent). A builder allows deferred KMS calls.
**Implementation:** `datachannel/encryption.go:13–45`.
**Trade-offs:** Adds an indirection level; significantly improves testability.

### Decision 3: Nonce prepended to ciphertext
**Context:** Standard practice for AES-GCM with random nonces. Each call generates a fresh nonce so the same key can be reused across messages.
**Implementation:** `encrypter.go:83–88`.
**Trade-offs:** Adds 12 bytes overhead per message. Correct for the use case.

---

## Current State

### What's Working
- KMS integration with session-scoped encryption context.
- AES-256-GCM encrypt/decrypt with per-message random nonce.
- `EncryptorBuilder` pattern enabling full datachannel test coverage without live KMS.
- Handshake integration: `CiphertextBlob` returned to agent in `HandshakeResponse`.
- Encryption challenge sub-protocol: decrypt + re-encrypt proves key possession.

### Known Issues
- `encrypter.go:107`: typo `"error decrypting encrypted test"` should be `"error decrypting encrypted text"`.
- `encrypter.go:80`: missing colon in error format string (`"error when generating nonce for encryption, %w"` vs `"...: %w"` convention used elsewhere).
- `encrypter.go:76–88`: wasted initial allocation (`make([]byte, nonceSize+len(plainText))`) followed by immediate discard; output size is also wrong by 16 bytes (GCM tag). See Future Enhancements.
- `Decrypt` will panic with a slice bounds error if passed a ciphertext shorter than 12 bytes.
- `datachannel.go:771`: KMS handshake failure does not abort the session; data flows in plaintext if encryption negotiation fails.

### Technical Debt
- `encrypter.go:21–23`: `KMSKeyProvider` interface defined but never used; method signature does not match `KMSGenerateDataKey`. Dead code.
- `encrypter.go:29`: return parameter name typo `ciptherTextBlob` propagated into generated mock.
- `encrypter.go:37`: `KMSService *kms.Client` is exported on `Encrypter` with no reason.
- `getAEAD` creates a new `aes.NewCipher` and `cipher.NewGCM` on every encrypt/decrypt call; could be created once at key generation and stored.
- No unit tests in `encryption/` package.

---

## Future Enhancements

### High Priority
- [ ] Fix `Decrypt` to return a descriptive error (not panic) when `len(cipherText) < nonceSize`.
- [ ] Fix `Encrypt` allocation: remove the wasted `make([]byte, nonceSize+len(plainText))`; use `append(nonce, aesgcm.Seal(nil, nonce, plainText, nil)...)`.
- [ ] Fix typo: `"error decrypting encrypted test"` → `"error decrypting encrypted text"` (`encrypter.go:107`).
- [ ] Write unit tests: round-trip, key split correctness, nonce format, error paths.

### Medium Priority
- [ ] Cache `aes.NewCipher` + `cipher.NewGCM` at key generation time (avoid per-call re-creation).
- [ ] Remove dead `KMSKeyProvider` interface (`encrypter.go:21–23`).
- [ ] Unexport `KMSService` field on `Encrypter`.
- [ ] Fix nonce error format string to use `": %w"` consistently.
- [ ] Fix return param typo `ciptherTextBlob` in `IEncrypter` and regenerate mock.

### Low Priority / Nice to Have
- [ ] Document the key asymmetry convention (which half is used for which direction) in a package-level comment.
- [ ] Add `GetKMSKeyID()` to `IEncrypter` interface (currently only on concrete `Encrypter`).
- [ ] Replace `nolint:mnd` on the `/2` with a named constant `halfKeySize`.

---

## Testing

### Current Coverage
No unit tests in `encryption/`. Coverage comes indirectly via `datachannel/streaming_test.go`:
- `TestHandshakeRequestHandler`: validates `GetEncryptedDataKey()` appears in `HandshakeResponse`; does not exercise real encrypt/decrypt.
- `TestHandleOutputMessageForExitCodePayloadTypeWithError`: injects mock `Decrypt` returning error; tests error propagation only.
- `mockEncryptorBuilder` in `streaming_test.go:562–574` asserts on `kmsKeyID`, `sessionID`, `instanceID`.

### Testing Gaps
- Round-trip: `Decrypt(Encrypt(x)) == x`.
- Key split: `decryptionKey` and `encryptionKey` are the correct halves.
- Nonce format: first 12 bytes of `Encrypt` output are the nonce used.
- Short ciphertext input to `Decrypt` (currently panics).
- `KMSGenerateDataKey` error propagation.
- `GetEncryptedDataKey` returns `CiphertextBlob`, not plaintext key.
- `KMSEncryptorBuilder.Build` production path (requires live KMS or localstack).
- The wasted allocation path in `Encrypt` (no test would catch a wrong-length output if content is correct).

---

## Documentation

### Current Documentation
- No package-level godoc.
- Field and constant names are self-documenting but the key asymmetry convention is implicit.

### Documentation Needs
- Package-level comment explaining the 64-byte split and directional key convention.
- Comment on `Encrypt`/`Decrypt` explaining the nonce-prepend wire format.

---

## Dependencies

### External Dependencies
- `github.com/aws/aws-sdk-go-v2/service/kms` — `GenerateDataKey` API.
- `crypto/aes`, `crypto/cipher` — AES-256-GCM.
- `crypto/rand` — cryptographically secure nonce generation.

### Internal Dependencies
- `log/` — `log.T` logger used in `KMSEncryptorBuilder`.
- Consumed by `datachannel/` via `IEncrypter` and `EncryptorBuilder`.

---

## Notes

**Discovered Information:**
- The 64-byte split with inverted half assignment is the AWS SSM agent convention; both client and agent recover the same key material from the `CiphertextBlob` and assign halves in opposite order.
- `KMSEncryptorBuilder` is in `datachannel/` not `encryption/` — this is the correct boundary: the builder needs the session/target ID context that the datachannel owns.
- The encryption challenge sub-protocol (decrypt-then-re-encrypt the agent's challenge) is distinct from the handshake; it provides mutual proof of key possession after key exchange.

**Retrospective Assessment:**
- The `EncryptorBuilder` pattern is well-designed for testability.
- The `Encrypt` allocation bug is the most likely source of a subtle production issue if the output length assumption is ever checked.
- The silent encryption downgrade on KMS failure is the highest-risk behaviour gap.

---

*This retrospective plan was created by analyzing existing code. Use `/start-feature kms-aes-gcm-encryption` to begin making improvements.*
