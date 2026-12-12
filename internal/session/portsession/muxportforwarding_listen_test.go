package portsession

import (
	"context"
	"log/slog"
	"net"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/xtaci/smux"
)

func TestHandleClientConnectionsReturnsListenerErrors(t *testing.T) {
	t.Parallel()

	p := &MuxPortForwarding{
		portParameters: PortParameters{LocalConnectionType: "unix", LocalUnixSocket: t.TempDir() + "/missing/dir/socket"},
		logger:         slog.New(slog.DiscardHandler),
	}

	require.Error(t, p.handleClientConnections(context.Background()))
}

func TestHandleClientConnectionsEndsCleanlyWhenCancelled(t *testing.T) {
	t.Parallel()

	p := &MuxPortForwarding{
		portParameters: PortParameters{LocalConnectionType: "tcp"},
		logger:         slog.New(slog.DiscardHandler),
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)

	go func() { done <- p.handleClientConnections(ctx) }()

	// Give the listener time to start before cancelling.
	time.Sleep(50 * time.Millisecond)
	cancel()

	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("handleClientConnections did not return after cancel")
	}
}

func TestHandleClientConnectionsReturnsAnErrorWhenAConnectionFails(t *testing.T) {
	t.Parallel()

	// A closed mux session makes acceptConnection fail to open a stream.
	clientConn, serverConn := net.Pipe()

	t.Cleanup(func() { _ = serverConn.Close() })

	muxSession, err := smux.Client(clientConn, nil)
	require.NoError(t, err)
	require.NoError(t, muxSession.Close())

	// t.TempDir is too long for a unix socket path on macOS (104 bytes).
	dir, err := os.MkdirTemp("", "hc") //nolint:usetesting // t.TempDir is too long for a unix socket path
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	socket := dir + "/s"
	p := &MuxPortForwarding{
		portParameters: PortParameters{LocalConnectionType: "unix", LocalUnixSocket: socket},
		muxClient:      &MuxClient{conn: clientConn, session: muxSession},
		logger:         slog.New(slog.DiscardHandler),
	}

	done := make(chan error, 1)

	go func() { done <- p.handleClientConnections(context.Background()) }()

	require.Eventually(t, func() bool {
		conn, dialErr := (&net.Dialer{}).DialContext(context.Background(), "unix", socket)
		if dialErr != nil {
			return false
		}

		_ = conn.Close()

		return true
	}, 5*time.Second, 10*time.Millisecond)

	select {
	case err := <-done:
		require.Error(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("handleClientConnections did not return after the connection failed")
	}
}

func TestSetupTCPListenerUsesTheConfiguredPort(t *testing.T) {
	t.Parallel()

	// Find a free port, then release it for setupTCPListener to take.
	probe, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "localhost:0")
	require.NoError(t, err)

	port := strconv.Itoa(probe.Addr().(*net.TCPAddr).Port) //nolint:forcetypeassert
	require.NoError(t, probe.Close())

	p := &MuxPortForwarding{
		portParameters: PortParameters{LocalPortNumber: port},
		logger:         slog.New(slog.DiscardHandler),
	}

	listener, err := p.setupTCPListener(context.Background())
	require.NoError(t, err)

	t.Cleanup(func() { _ = listener.Close() })

	require.Equal(t, port, strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)) //nolint:forcetypeassert
	require.Equal(t, port, p.portParameters.LocalPortNumber)
}
