package portsession

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/xtaci/smux"
)

func newTestMgsConn(t *testing.T) *MgsConn {
	t.Helper()

	listener, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "localhost:0")
	require.NoError(t, err)

	conn, peer := net.Pipe()

	t.Cleanup(func() {
		_ = listener.Close()
		_ = peer.Close()
	})

	return &MgsConn{listener: listener, conn: conn}
}

func newTestMuxClient(t *testing.T) *MuxClient {
	t.Helper()

	conn, peer := net.Pipe()

	t.Cleanup(func() { _ = peer.Close() })

	sess, err := smux.Client(conn, nil)
	require.NoError(t, err)

	return &MuxClient{conn: conn, session: sess}
}

func TestMuxPortForwardingStop(t *testing.T) {
	t.Parallel()

	t.Run("closes the connections and removes the socket file", func(t *testing.T) {
		t.Parallel()

		socketFile := filepath.Join(t.TempDir(), "mux.sock")
		require.NoError(t, os.WriteFile(socketFile, nil, 0o600))

		p := &MuxPortForwarding{mgsConn: newTestMgsConn(t), muxClient: newTestMuxClient(t), socketFile: socketFile}

		require.NoError(t, p.Stop())

		_, err := p.mgsConn.listener.Accept()
		require.ErrorIs(t, err, net.ErrClosed)
		assert.True(t, p.muxClient.session.IsClosed())
		assert.NoFileExists(t, socketFile)
	})

	t.Run("succeeds with nothing open", func(t *testing.T) {
		t.Parallel()

		p := &MuxPortForwarding{socketFile: filepath.Join(t.TempDir(), "missing.sock")}

		require.NoError(t, p.Stop())
	})

	t.Run("reports a failure to close the MGS connection", func(t *testing.T) {
		t.Parallel()

		p := &MuxPortForwarding{mgsConn: newTestMgsConn(t), socketFile: filepath.Join(t.TempDir(), "missing.sock")}
		require.NoError(t, p.mgsConn.listener.Close())

		require.ErrorContains(t, p.Stop(), "closing MGS connection")
	})

	t.Run("reports a failure to close the mux client", func(t *testing.T) {
		t.Parallel()

		p := &MuxPortForwarding{muxClient: newTestMuxClient(t), socketFile: filepath.Join(t.TempDir(), "missing.sock")}
		require.NoError(t, p.muxClient.session.Close())

		require.ErrorContains(t, p.Stop(), "closing mux client")
	})

	t.Run("reports a failure to remove the socket file", func(t *testing.T) {
		t.Parallel()

		// A non-empty directory cannot be removed with os.Remove.
		socketFile := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(socketFile, "keep"), nil, 0o600))

		p := &MuxPortForwarding{socketFile: socketFile}

		require.ErrorContains(t, p.Stop(), "cleaning up")
	})
}
