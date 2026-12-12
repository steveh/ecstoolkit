package cluster

import (
	"log/slog"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGetUserID(t *testing.T) {
	t.Parallel()

	t.Run("returns the cached user ID without calling STS", func(t *testing.T) {
		t.Parallel()

		client, calls := newTestSTSClient(t, http.StatusOK)
		c := &Cluster{stsClient: client, userID: "AIDACACHED", logger: slog.New(slog.DiscardHandler)}

		got, err := c.getUserID(t.Context())

		require.NoError(t, err)
		assert.Equal(t, "AIDACACHED", got)
		assert.Zero(t, calls.Load())
	})

	t.Run("asks STS once and caches the answer", func(t *testing.T) {
		t.Parallel()

		client, calls := newTestSTSClient(t, http.StatusOK)
		c := &Cluster{stsClient: client, logger: slog.New(slog.DiscardHandler)}

		got, err := c.getUserID(t.Context())
		require.NoError(t, err)
		assert.Equal(t, "AIDATESTUSER", got)

		got, err = c.getUserID(t.Context())
		require.NoError(t, err)
		assert.Equal(t, "AIDATESTUSER", got)
		assert.Equal(t, int32(1), calls.Load())
	})

	t.Run("reports an STS failure", func(t *testing.T) {
		t.Parallel()

		client, _ := newTestSTSClient(t, http.StatusForbidden)
		c := &Cluster{stsClient: client, logger: slog.New(slog.DiscardHandler)}

		got, err := c.getUserID(t.Context())

		require.ErrorContains(t, err, "get caller identity")
		assert.Empty(t, got)
	})
}
