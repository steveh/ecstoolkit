package communicator

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/steveh/ecstoolkit/config"
	"github.com/steveh/ecstoolkit/log"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// lockedBuffer is a bytes.Buffer that is safe to write from the ping goroutine while the test reads it.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.Write(p) //nolint:wrapcheck // bytes.Buffer.Write never fails
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.String()
}

func TestReadMessageRetriesUntilTheRetryLimit(t *testing.T) {
	t.Parallel()

	// The server closes each connection as soon as it is upgraded, so every read fails.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		upgrader := mockUpgrader()

		conn, err := upgrader.Upgrade(w, req, nil)
		if err != nil {
			return
		}

		_ = conn.Close()
	}))
	t.Cleanup(srv.Close)

	u, err := url.Parse(srv.URL)
	require.NoError(t, err)

	u.Scheme = "ws"

	var logs lockedBuffer

	channel, err := NewWebSocketChannel(u.String(), defaultChannelToken, nil, log.NewSlogger(slog.New(slog.NewTextHandler(&logs, nil))))
	require.NoError(t, err)
	require.NoError(t, channel.Open())

	t.Cleanup(func() { _ = channel.Close() })

	_, err = channel.ReadMessage()

	require.ErrorContains(t, err, "reached retry limit for receiving messages")
	assert.Equal(t, config.RetryAttempt, strings.Count(logs.String(), "Error receiving message"))
}
