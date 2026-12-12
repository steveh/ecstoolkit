package cluster

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sts"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const callerIdentityResponse = `<GetCallerIdentityResponse xmlns="https://sts.amazonaws.com/doc/2011-06-15/">
  <GetCallerIdentityResult>
    <Arn>arn:aws:iam::123456789012:user/test</Arn>
    <UserId>AIDATESTUSER</UserId>
    <Account>123456789012</Account>
  </GetCallerIdentityResult>
  <ResponseMetadata><RequestId>test</RequestId></ResponseMetadata>
</GetCallerIdentityResponse>`

// newTestSTSClient returns an STS client whose GetCallerIdentity is answered by a local server, and a count of the calls.
func newTestSTSClient(t *testing.T, status int) (*sts.Client, *atomic.Int32) {
	t.Helper()

	var calls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "text/xml")
		w.WriteHeader(status)

		if status == http.StatusOK {
			_, _ = w.Write([]byte(callerIdentityResponse))
		}
	}))
	t.Cleanup(srv.Close)

	client := sts.New(sts.Options{
		Region:           "us-east-1",
		BaseEndpoint:     aws.String(srv.URL),
		Credentials:      aws.AnonymousCredentials{},
		HTTPClient:       srv.Client(),
		RetryMaxAttempts: 1,
	})

	return client, &calls
}

func TestGetAccountID(t *testing.T) {
	t.Parallel()

	t.Run("returns the cached account ID without calling STS", func(t *testing.T) {
		t.Parallel()

		client, calls := newTestSTSClient(t, http.StatusOK)
		c := &Cluster{stsClient: client, accountID: "999999999999", logger: slog.New(slog.DiscardHandler)}

		got, err := c.getAccountID(t.Context())

		require.NoError(t, err)
		assert.Equal(t, "999999999999", got)
		assert.Zero(t, calls.Load())
	})

	t.Run("asks STS once and caches the answer", func(t *testing.T) {
		t.Parallel()

		client, calls := newTestSTSClient(t, http.StatusOK)
		c := &Cluster{stsClient: client, logger: slog.New(slog.DiscardHandler)}

		got, err := c.getAccountID(t.Context())
		require.NoError(t, err)
		assert.Equal(t, "123456789012", got)

		got, err = c.getAccountID(t.Context())
		require.NoError(t, err)
		assert.Equal(t, "123456789012", got)
		assert.Equal(t, int32(1), calls.Load())
	})

	t.Run("reports an STS failure", func(t *testing.T) {
		t.Parallel()

		client, _ := newTestSTSClient(t, http.StatusForbidden)
		c := &Cluster{stsClient: client, logger: slog.New(slog.DiscardHandler)}

		got, err := c.getAccountID(t.Context())

		require.ErrorContains(t, err, "get caller identity")
		assert.Empty(t, got)
	})
}
