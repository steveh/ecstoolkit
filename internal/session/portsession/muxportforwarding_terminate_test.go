package portsession

import (
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/steveh/ecstoolkit/internal/message"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMuxPortForwardingTerminate(t *testing.T) {
	t.Parallel()

	newSocketFile := func(t *testing.T) string {
		t.Helper()

		socketFile := filepath.Join(t.TempDir(), "mux.sock")
		require.NoError(t, os.WriteFile(socketFile, nil, 0o600))

		return socketFile
	}

	t.Run("sends the terminate flag and stops the session", func(t *testing.T) {
		t.Parallel()

		sess := &recordingSession{}
		socketFile := newSocketFile(t)
		p := &MuxPortForwarding{session: sess, socketFile: socketFile, logger: slog.New(slog.DiscardHandler)}

		require.NoError(t, p.terminate(t.Context()))
		assert.Equal(t, []message.PayloadTypeFlag{message.TerminateSession}, sess.flags)
		assert.NoFileExists(t, socketFile)
	})

	t.Run("does not stop the session when the flag cannot be sent", func(t *testing.T) {
		t.Parallel()

		sess := &recordingSession{flagErr: errFlagFailed}
		socketFile := newSocketFile(t)
		p := &MuxPortForwarding{session: sess, socketFile: socketFile, logger: slog.New(slog.DiscardHandler)}

		require.ErrorIs(t, p.terminate(t.Context()), errFlagFailed)
		assert.FileExists(t, socketFile)
	})

	t.Run("reports a failure to stop the session", func(t *testing.T) {
		t.Parallel()

		// A non-empty directory cannot be removed with os.Remove.
		socketFile := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(socketFile, "keep"), nil, 0o600))

		p := &MuxPortForwarding{session: &recordingSession{}, socketFile: socketFile, logger: slog.New(slog.DiscardHandler)}

		require.ErrorContains(t, p.terminate(t.Context()), "stopping session")
	})
}
