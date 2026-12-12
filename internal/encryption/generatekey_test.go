package encryption

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/kms"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newTestKMSClient returns a KMS client whose GenerateDataKey is answered by a local server.
func newTestKMSClient(t *testing.T, status int, cipherText, plainText []byte) *kms.Client {
	t.Helper()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/x-amz-json-1.1")
		w.WriteHeader(status)

		if status == http.StatusOK {
			_, _ = fmt.Fprintf(w, `{"CiphertextBlob":%q,"KeyId":"key","Plaintext":%q}`,
				base64.StdEncoding.EncodeToString(cipherText), base64.StdEncoding.EncodeToString(plainText))
		} else {
			_, _ = w.Write([]byte(`{"__type":"AccessDeniedException","message":"denied"}`))
		}
	}))
	t.Cleanup(srv.Close)

	return kms.New(kms.Options{
		Region:           "us-east-1",
		BaseEndpoint:     aws.String(srv.URL),
		Credentials:      aws.AnonymousCredentials{},
		HTTPClient:       srv.Client(),
		RetryMaxAttempts: 1,
	})
}

func TestNewEncrypterSplitsTheDataKey(t *testing.T) {
	t.Parallel()

	t.Run("uses the first half to decrypt and the second half to encrypt", func(t *testing.T) {
		t.Parallel()

		decryptHalf := bytes.Repeat([]byte{1}, 32)
		encryptHalf := bytes.Repeat([]byte{2}, 32)
		client := newTestKMSClient(t, http.StatusOK, []byte("cipher"), append(append([]byte{}, decryptHalf...), encryptHalf...))

		e, err := NewEncrypter(t.Context(), slog.New(slog.DiscardHandler), "key", Context{}, client)

		require.NoError(t, err)
		assert.Equal(t, decryptHalf, e.decryptionKey)
		assert.Equal(t, encryptHalf, e.encryptionKey)
		assert.Equal(t, []byte("cipher"), e.GetEncryptedDataKey())
	})

	t.Run("reports a KMS failure", func(t *testing.T) {
		t.Parallel()

		client := newTestKMSClient(t, http.StatusBadRequest, nil, nil)

		_, err := NewEncrypter(t.Context(), slog.New(slog.DiscardHandler), "key", Context{}, client)

		require.ErrorContains(t, err, "generating data key from KMS")
	})
}
