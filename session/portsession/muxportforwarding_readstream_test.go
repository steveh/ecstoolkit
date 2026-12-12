package portsession

import (
	"context"
	"io"
	"net"
	"testing"
	"time"

	"github.com/steveh/ecstoolkit/log"
	"github.com/stretchr/testify/require"
)

// failingConn fails every read with err.
type failingConn struct {
	net.Conn

	err error
}

func (c failingConn) Read([]byte) (int, error) { return 0, c.err }

func TestMuxPortForwardingReadStreamEnds(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		readErr error
		wantErr error
	}{
		{name: "cleanly when the agent connection closes", readErr: io.EOF},
		{name: "with the error when reading from the agent fails", readErr: errRead, wantErr: errRead},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			p := &MuxPortForwarding{
				portParameters: PortParameters{LocalConnectionType: "tcp"},
				mgsConn:        &MgsConn{conn: failingConn{err: tc.readErr}},
				logger:         log.NewMockLog(),
			}

			done := make(chan error, 1)

			go func() { done <- p.ReadStream(context.Background()) }()

			select {
			case err := <-done:
				if tc.wantErr == nil {
					require.NoError(t, err)
				} else {
					require.ErrorIs(t, err, tc.wantErr)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("ReadStream did not return")
			}
		})
	}
}
