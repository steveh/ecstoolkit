package portsession

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/steveh/ecstoolkit/log"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMuxPortForwardingInitializeStreams(t *testing.T) {
	t.Parallel()

	t.Run("listens on a socket in the temp directory named after the session", func(t *testing.T) {
		t.Parallel()

		p := &MuxPortForwarding{sessionID: t.Name(), logger: log.NewMockLog()}

		require.NoError(t, p.InitializeStreams("3.1.1512.0"))
		t.Cleanup(func() { _ = p.Stop() })

		want, err := getUnixSocketPath(t.Name(), os.TempDir(), "session_manager_plugin_mux.sock")
		require.NoError(t, err)
		assert.Equal(t, want, p.socketFile)
		assert.Equal(t, filepath.Clean(os.TempDir()), filepath.Dir(p.socketFile))
		require.NotNil(t, p.mgsConn)
		require.NotNil(t, p.muxClient)
	})

	t.Run("removes the socket file when initialization fails", func(t *testing.T) {
		t.Parallel()

		socketFile, err := getUnixSocketPath(t.Name(), os.TempDir(), "session_manager_plugin_mux.sock")
		require.NoError(t, err)

		// A regular file at the socket path makes listening fail.
		require.NoError(t, os.WriteFile(socketFile, nil, 0o600))
		t.Cleanup(func() { _ = os.Remove(socketFile) })

		var logs bytes.Buffer

		p := &MuxPortForwarding{sessionID: t.Name(), logger: log.NewSlogger(slog.New(slog.NewTextHandler(&logs, nil)))}

		require.ErrorContains(t, p.InitializeStreams("3.1.1512.0"), "initializing streams")
		assert.NoFileExists(t, socketFile)
		assert.NotContains(t, logs.String(), "Error cleaning up")
	})
}
