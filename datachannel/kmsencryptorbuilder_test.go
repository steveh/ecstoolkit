package datachannel

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/kms"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newKMSServer answers GenerateDataKey with status and records the request's encryption context.
func newKMSServer(t *testing.T, status int, gotContext *map[string]string) *kms.Client {
	t.Helper()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)

		var req struct {
			EncryptionContext map[string]string `json:"EncryptionContext"`
		}

		_ = json.Unmarshal(body, &req)
		*gotContext = req.EncryptionContext

		w.Header().Set("Content-Type", "application/x-amz-json-1.1")
		w.WriteHeader(status)

		if status != http.StatusOK {
			_, _ = w.Write([]byte(`{"__type":"AccessDeniedException","message":"denied"}`))

			return
		}

		key := base64.StdEncoding.EncodeToString(make([]byte, 64))
		_, _ = fmt.Fprintf(w, `{"CiphertextBlob":%q,"KeyId":"key","Plaintext":%q}`, key, key)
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

func TestKMSEncryptorBuilderBuild(t *testing.T) {
	t.Parallel()

	t.Run("builds an encrypter for the session and target", func(t *testing.T) {
		t.Parallel()

		var gotContext map[string]string

		builder, err := NewKMSEncryptorBuilder(newKMSServer(t, http.StatusOK, &gotContext), slog.New(slog.DiscardHandler))
		require.NoError(t, err)

		encrypter, err := builder.Build(t.Context(), kmsKeyID, sessionID, instanceID)

		require.NoError(t, err)
		assert.NotNil(t, encrypter)
		assert.Equal(t, map[string]string{"aws:ssm:SessionId": sessionID, "aws:ssm:TargetId": instanceID}, gotContext)
	})

	t.Run("returns the KMS error", func(t *testing.T) {
		t.Parallel()

		var gotContext map[string]string

		builder, err := NewKMSEncryptorBuilder(newKMSServer(t, http.StatusBadRequest, &gotContext), slog.New(slog.DiscardHandler))
		require.NoError(t, err)

		encrypter, err := builder.Build(t.Context(), kmsKeyID, sessionID, instanceID)

		require.ErrorContains(t, err, "creating encryptor")
		assert.Nil(t, encrypter)
	})
}
