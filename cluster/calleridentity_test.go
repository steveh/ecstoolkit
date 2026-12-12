package cluster

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecs"
	ecstypes "github.com/aws/aws-sdk-go-v2/service/ecs/types"
	"github.com/aws/aws-sdk-go-v2/service/sts"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const callerIdentityResponse = `<GetCallerIdentityResponse xmlns="https://sts.amazonaws.com/doc/2011-06-15/">
  <GetCallerIdentityResult>
    <Arn>%s</Arn>
    <UserId>AIDATESTUSER</UserId>
    <Account>123456789012</Account>
  </GetCallerIdentityResult>
  <ResponseMetadata><RequestId>test</RequestId></ResponseMetadata>
</GetCallerIdentityResponse>`

// newTestSTSClient returns an STS client whose GetCallerIdentity is answered with callerARN by a local server,
// and a count of the calls.
func newTestSTSClient(t *testing.T, status int, callerARN string) (*sts.Client, *atomic.Int32) {
	t.Helper()

	var calls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "text/xml")
		w.WriteHeader(status)

		if status == http.StatusOK {
			_, _ = fmt.Fprintf(w, callerIdentityResponse, callerARN)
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

func TestCallerIdentity(t *testing.T) {
	t.Parallel()

	const awsCaller = "arn:aws:iam::123456789012:user/test"

	t.Run("returns the cached identity without calling STS", func(t *testing.T) {
		t.Parallel()

		client, calls := newTestSTSClient(t, http.StatusOK, awsCaller)
		c := &Cluster{stsClient: client, partition: "aws-us-gov", accountID: "999999999999", logger: slog.New(slog.DiscardHandler)}

		partition, accountID, err := c.callerIdentity(t.Context())

		require.NoError(t, err)
		assert.Equal(t, "aws-us-gov", partition)
		assert.Equal(t, "999999999999", accountID)
		assert.Zero(t, calls.Load())
	})

	t.Run("asks STS once and caches the answer", func(t *testing.T) {
		t.Parallel()

		client, calls := newTestSTSClient(t, http.StatusOK, awsCaller)
		c := &Cluster{stsClient: client, logger: slog.New(slog.DiscardHandler)}

		for range 2 {
			partition, accountID, err := c.callerIdentity(t.Context())
			require.NoError(t, err)
			assert.Equal(t, "aws", partition)
			assert.Equal(t, "123456789012", accountID)
		}

		assert.Equal(t, int32(1), calls.Load())
	})

	t.Run("asks STS once for concurrent callers", func(t *testing.T) {
		t.Parallel()

		client, calls := newTestSTSClient(t, http.StatusOK, awsCaller)
		c := &Cluster{stsClient: client, logger: slog.New(slog.DiscardHandler)}

		var (
			wg         sync.WaitGroup
			accountIDs [8]string
			errs       [8]error
		)

		for i := range accountIDs {
			wg.Go(func() {
				_, accountIDs[i], errs[i] = c.callerIdentity(t.Context())
			})
		}

		wg.Wait()

		for i := range accountIDs {
			require.NoError(t, errs[i])
			assert.Equal(t, "123456789012", accountIDs[i])
		}

		assert.Equal(t, int32(1), calls.Load())
	})

	t.Run("reports an STS failure and does not cache it", func(t *testing.T) {
		t.Parallel()

		client, calls := newTestSTSClient(t, http.StatusForbidden, awsCaller)
		c := &Cluster{stsClient: client, logger: slog.New(slog.DiscardHandler)}

		for range 2 {
			partition, accountID, err := c.callerIdentity(t.Context())
			require.ErrorContains(t, err, "get caller identity")
			assert.Empty(t, partition)
			assert.Empty(t, accountID)
		}

		assert.Equal(t, int32(2), calls.Load())
	})

	t.Run("reports a caller ARN that does not parse and does not cache it", func(t *testing.T) {
		t.Parallel()

		client, calls := newTestSTSClient(t, http.StatusOK, "not-an-arn")
		c := &Cluster{stsClient: client, logger: slog.New(slog.DiscardHandler)}

		for range 2 {
			_, accountID, err := c.callerIdentity(t.Context())
			require.ErrorContains(t, err, "parse caller ARN")
			assert.Empty(t, accountID)
		}

		assert.Equal(t, int32(2), calls.Load())
	})
}

func TestAggregateLogGroupARNsUsesCallerPartition(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/x-amz-json-1.1")
		_, _ = w.Write([]byte(`{"taskDefinition":{"containerDefinitions":[` +
			`{"logConfiguration":{"logDriver":"awslogs","options":{"awslogs-group":"/ecs/web"}}}]}}`))
	}))
	t.Cleanup(srv.Close)

	ecsClient := ecs.New(ecs.Options{
		Region:           "cn-north-1",
		BaseEndpoint:     aws.String(srv.URL),
		Credentials:      aws.AnonymousCredentials{},
		HTTPClient:       srv.Client(),
		RetryMaxAttempts: 1,
	})
	stsClient, _ := newTestSTSClient(t, http.StatusOK, "arn:aws-cn:iam::123456789012:user/test")
	c := &Cluster{ecsClient: ecsClient, stsClient: stsClient, region: "cn-north-1", logger: slog.New(slog.DiscardHandler)}

	got, err := c.AggregateLogGroupARNs(t.Context(), []ecstypes.Service{{TaskDefinition: aws.String("web:1")}})

	require.NoError(t, err)
	assert.Equal(t, []string{"arn:aws-cn:logs:cn-north-1:123456789012:log-group:/ecs/web"}, got)
}
