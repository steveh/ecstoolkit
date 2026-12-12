package shellsession

import (
	"testing"

	"github.com/steveh/ecstoolkit/internal/session"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// closeRecorder returns closeErr from Close.
type closeRecorder struct {
	session.ISessionTypeSupport

	closeErr error
}

func (r closeRecorder) Close() error { return r.closeErr }

func TestShellSessionStop(t *testing.T) {
	t.Parallel()

	t.Run("closes the session and shuts down", func(t *testing.T) {
		t.Parallel()

		shutdown := false
		s := &ShellSession{session: closeRecorder{}, shutdown: func() { shutdown = true }}

		require.NoError(t, s.Stop())
		assert.True(t, shutdown)
	})

	t.Run("returns a failure to close without shutting down", func(t *testing.T) {
		t.Parallel()

		shutdown := false
		s := &ShellSession{session: closeRecorder{closeErr: errMock}, shutdown: func() { shutdown = true }}

		require.ErrorIs(t, s.Stop(), errMock)
		assert.False(t, shutdown)
	})
}
