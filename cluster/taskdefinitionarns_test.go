package cluster

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecs"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newTestECSCluster returns a Cluster whose ListTaskDefinitions is answered from pages by a local server,
// and a count of the calls. A nil page fails the call.
func newTestECSCluster(t *testing.T, pages [][]string) (*Cluster, *atomic.Int32) {
	t.Helper()

	var calls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			NextToken string `json:"nextToken"`
		}

		_ = json.NewDecoder(r.Body).Decode(&in)

		page := int(calls.Add(1)) - 1
		if in.NextToken == "" {
			page = 0
		}

		w.Header().Set("Content-Type", "application/x-amz-json-1.1")

		if pages[page] == nil {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"__type":"ClientException","message":"denied"}`))

			return
		}

		out := map[string]any{"taskDefinitionArns": pages[page]}
		if page+1 < len(pages) {
			out["nextToken"] = "more"
		}

		assert.NoError(t, json.NewEncoder(w).Encode(out))
	}))
	t.Cleanup(srv.Close)

	client := ecs.New(ecs.Options{
		Region:           "us-east-1",
		BaseEndpoint:     aws.String(srv.URL),
		Credentials:      aws.AnonymousCredentials{},
		HTTPClient:       srv.Client(),
		RetryMaxAttempts: 1,
	})

	return &Cluster{ecsClient: client, logger: slog.New(slog.DiscardHandler)}, &calls
}

func TestTaskDefinitionARNs(t *testing.T) {
	t.Parallel()

	t.Run("yields every page in order", func(t *testing.T) {
		t.Parallel()

		c, calls := newTestECSCluster(t, [][]string{{"web:3", "web:2"}, {"web:1"}})

		var got []string

		for arn, err := range c.TaskDefinitionARNs(t.Context(), "web") {
			require.NoError(t, err)

			got = append(got, arn)
		}

		assert.Equal(t, []string{"web:3", "web:2", "web:1"}, got)
		assert.Equal(t, int32(2), calls.Load())
	})

	t.Run("stops listing when the caller stops", func(t *testing.T) {
		t.Parallel()

		c, calls := newTestECSCluster(t, [][]string{{"web:3", "web:2"}, {"web:1"}})

		for arn, err := range c.TaskDefinitionARNs(t.Context(), "web") {
			require.NoError(t, err)
			assert.Equal(t, "web:3", arn)

			break
		}

		assert.Equal(t, int32(1), calls.Load())
	})

	t.Run("yields the listing error once", func(t *testing.T) {
		t.Parallel()

		c, _ := newTestECSCluster(t, [][]string{nil})

		var errs []error

		for arn, err := range c.TaskDefinitionARNs(t.Context(), "web") {
			assert.Empty(t, arn)

			errs = append(errs, err)
		}

		require.Len(t, errs, 1)
		require.ErrorContains(t, errs[0], "listing task definitions")
	})
}
