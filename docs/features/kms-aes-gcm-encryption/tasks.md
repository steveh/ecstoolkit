# KMS AES-GCM Encryption - Task Checklist

**Last Updated:** 2026-05-31
**Progress:** Complete (Existing Feature)

---

## Original Implementation (COMPLETED)

- [x] IEncrypter interface and Encrypter struct
- [x] KMS GenerateDataKey integration with session-scoped encryption context
- [x] 64-byte key split into directional decryption/encryption halves
- [x] AES-256-GCM encrypt with prepended 12-byte random nonce
- [x] AES-256-GCM decrypt with nonce extraction
- [x] GetEncryptedDataKey returns CiphertextBlob for handshake response
- [x] EncryptorBuilder interface and KMSEncryptorBuilder production implementation
- [x] mockencryptorbuilder and IEncrypter mock for datachannel tests
- [x] Retrospective documentation created

---

## Future Enhancements

See `implementation.md` Future Enhancements for full list. Highest priority:

- [ ] Add bounds check in `Decrypt`: return error (not panic) when `len(cipherText) < 12` (`encrypter.go`)
- [ ] Fix `Encrypt` allocation: remove wasted `make([]byte, nonceSize+len(plainText))` on line 76; use `append(nonce, aesgcm.Seal(nil, nonce, plainText, nil)...)` (`encrypter.go`)
- [ ] Fix typo `"error decrypting encrypted test"` → `"text"` (`encrypter.go:107`)
- [ ] Write unit tests: round-trip, key split, nonce format, short-ciphertext guard, error paths
- [ ] Cache `aes.NewCipher` + `cipher.NewGCM` at key generation time
- [ ] Remove dead `KMSKeyProvider` interface (`encrypter.go:21–23`)

---

*This task file was created retrospectively. Add new tasks here when working on enhancements.*
