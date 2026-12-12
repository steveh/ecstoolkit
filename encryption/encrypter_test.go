package encryption

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEncrypterEncrypt(t *testing.T) {
	t.Parallel()

	t.Run("prefixes a fresh nonce and decrypts with the same key", func(t *testing.T) {
		t.Parallel()

		key := bytes.Repeat([]byte{7}, 32)
		e := &Encrypter{encryptionKey: key, decryptionKey: key}
		plainText := []byte("longer than the twelve byte nonce")

		first, err := e.Encrypt(plainText)
		require.NoError(t, err)

		second, err := e.Encrypt(plainText)
		require.NoError(t, err)

		// GCM adds a 16 byte tag after the nonce and the cipher text.
		assert.Len(t, first, nonceSize+len(plainText)+16)
		assert.NotEqual(t, first[:nonceSize], second[:nonceSize])

		decrypted, err := e.Decrypt(first)
		require.NoError(t, err)
		assert.Equal(t, plainText, decrypted)
	})

	t.Run("reports an invalid key", func(t *testing.T) {
		t.Parallel()

		e := &Encrypter{encryptionKey: []byte("short")}

		_, err := e.Encrypt([]byte("x"))

		require.ErrorContains(t, err, "getAEAD")
	})
}
