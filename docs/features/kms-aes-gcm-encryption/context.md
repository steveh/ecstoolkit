# KMS AES-GCM Encryption - Context & Decisions

**Last Updated:** 2026-05-31
**Current Phase:** Retrospective Documentation
**Status:** Documented (Existing Feature)

---

## Quick Status

**What's Done:**
- Feature fully implemented (existing code).
- Retrospective documentation created.

**What's Next:**
- Highest-priority fix: add a bounds check in `Decrypt` for `len(cipherText) < 12` (currently panics).
- Second priority: fix the wasted allocation in `Encrypt` (`encrypter.go:76–88`).

**Blockers:**
- None.

---

## Key Files

- `encryption/encrypter.go` — `IEncrypter` interface; `Encrypter` struct; `Encrypt`, `Decrypt`, `generateEncryptionKey`
- `encryption/kmsservice.go` — `KMSGenerateDataKey` KMS wrapper
- `encryption/mocks/IEncrypter.go` — mockery-generated mock
- `encryption/mocks/mockencryptorbuilder.go` — `EncryptorBuilder` mock
- `datachannel/encryption.go` — `EncryptorBuilder` interface; `KMSEncryptorBuilder` production implementation

---

## Important Decisions

**64-byte key split with directional halves:** Both client and agent call `GenerateDataKey` on the same `CiphertextBlob`, recovering the same 64 bytes. Client uses bytes 32–63 to encrypt (send), bytes 0–31 to decrypt (receive). The agent uses the inverse assignment. This is the AWS SSM convention; it is not documented in comments.

**EncryptorBuilder lazy injection:** The KMS key ID arrives from the agent during the handshake, after `DataChannel` is constructed. The builder is injected at construction and `Build()` is called lazily during handshake processing.

**Nonce-prepend wire format:** Each `Encrypt` call generates a fresh 12-byte random nonce from `crypto/rand` and prepends it to the ciphertext. Wire format: `[12-byte nonce][len(plaintext)+16-byte GCM ciphertext+tag]`.

**Silent encryption downgrade:** If KMS fails during handshake, `c.encryptionEnabled` stays `false` and the session continues in plaintext. This matches the SSM agent's error-response handling but is a security-relevant behaviour not documented in code.

---

## Gotchas & Learnings

- `Decrypt` will **panic** (slice bounds out of range) if given a ciphertext shorter than 12 bytes. There is no guard.
- `Encrypt` has a wasted allocation on line 76 (`encrypter.go`) and the allocation size is wrong by 16 bytes (GCM tag size). The output is correct because the subsequent appends build the slice from scratch, but the code is misleading.
- `encrypter.go:107`: error string says `"error decrypting encrypted test"` (typo — should be "text").
- `KMSKeyProvider` interface (`encrypter.go:21–23`) is defined but dead — never used.
- `getAEAD` creates a new `aes.NewCipher` + `cipher.NewGCM` on every call. For high-throughput sessions this is repeated work.
- `KMSEncryptorBuilder` is in `datachannel/`, not `encryption/`. This is intentional: it needs access to `sessionID` and `targetID` that the datachannel owns.

---

*This context file was created retrospectively by analyzing existing code.*
