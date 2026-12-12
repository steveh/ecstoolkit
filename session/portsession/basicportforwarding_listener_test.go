package portsession

import (
	"errors"
	"log/slog"
	"net"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var errListen = errors.New("listen failed")

func TestBasicPortForwardingStartLocalListener(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		params      PortParameters
		listenErr   error
		wantNetwork string
		wantAddress string
		wantErr     error
	}{
		{
			name:        "opens the unix socket",
			params:      PortParameters{LocalConnectionType: "unix", LocalUnixSocket: "/tmp/s.sock"},
			wantNetwork: "unix",
			wantAddress: "/tmp/s.sock",
		},
		{
			name:        "returns a unix socket error",
			params:      PortParameters{LocalConnectionType: "unix", LocalUnixSocket: "/tmp/s.sock"},
			listenErr:   errListen,
			wantNetwork: "unix",
			wantAddress: "/tmp/s.sock",
			wantErr:     errListen,
		},
		{
			name:        "opens a localhost TCP port and records the port it got",
			wantNetwork: "tcp",
			wantAddress: "localhost:0",
		},
		{
			name:        "returns a TCP error",
			listenErr:   errListen,
			wantNetwork: "tcp",
			wantAddress: "localhost:0",
			wantErr:     errListen,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var gotNetwork, gotAddress string

			p := &BasicPortForwarding{
				portParameters: tc.params,
				logger:         slog.New(slog.DiscardHandler),
				buildListener: func(network, address string) (net.Listener, error) {
					gotNetwork, gotAddress = network, address

					if tc.listenErr != nil {
						return nil, tc.listenErr
					}

					return net.Listen("tcp", "127.0.0.1:0") //nolint:noctx
				},
			}

			listener, err := p.startLocalListener("0")

			assert.Equal(t, tc.wantNetwork, gotNetwork, "network")
			assert.Equal(t, tc.wantAddress, gotAddress, "address")

			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				assert.Nil(t, listener)

				return
			}

			require.NoError(t, err)
			require.NotNil(t, listener)

			t.Cleanup(func() { _ = listener.Close() })

			if tc.wantNetwork == "tcp" {
				port := listener.Addr().(*net.TCPAddr).Port //nolint:forcetypeassert
				assert.Equal(t, strconv.Itoa(port), p.portParameters.LocalPortNumber)
			}
		})
	}
}

func TestBasicPortForwardingStartLocalConnPort(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		localPort   string
		wantAddress string
	}{
		{name: "lets the system choose a port when none is set", wantAddress: "localhost:0"},
		{name: "uses the configured local port", localPort: "5555", wantAddress: "localhost:5555"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var gotAddress string

			conn, peer := net.Pipe()

			t.Cleanup(func() { _ = conn.Close(); _ = peer.Close() })

			p := &BasicPortForwarding{
				portParameters: PortParameters{LocalPortNumber: tc.localPort},
				logger:         slog.New(slog.DiscardHandler),
				buildListener: func(_, address string) (net.Listener, error) {
					gotAddress = address

					return net.Listen("tcp", "127.0.0.1:0") //nolint:noctx
				},
				acceptConnection: func(net.Listener) (net.Conn, error) { return conn, nil },
			}

			require.NoError(t, p.startLocalConn(t.Context()))
			t.Cleanup(func() { _ = p.listener.Close() })

			assert.Equal(t, tc.wantAddress, gotAddress)
			assert.Equal(t, conn, p.stream)
		})
	}
}
