package portsession

import (
	"context"
	"errors"
	"net"
	"testing"

	"github.com/steveh/ecstoolkit/log"
	"github.com/steveh/ecstoolkit/message"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var (
	errTerminateFailed = errors.New("terminate failed")
	errCloseFailed     = errors.New("close failed")
)

// closeRecorder records Close and returns closeErr.
type closeRecorder struct {
	net.Conn

	closed   bool
	closeErr error
}

func (c *closeRecorder) Close() error {
	c.closed = true

	return c.closeErr
}

func TestBasicPortForwardingTerminate(t *testing.T) {
	t.Parallel()

	const (
		newAgent = "3.0.0.0"
		oldAgent = "2.3.0.0"
	)

	tests := []struct {
		name           string
		agentVersion   string
		flagErr        error
		terminateErr   error
		closeErr       error
		wantFlags      []message.PayloadTypeFlag
		wantTerminated int
		wantClosed     bool
		wantErr        error
	}{
		{
			name: "sends the terminate flag and closes the stream on a new agent", agentVersion: newAgent,
			wantFlags: []message.PayloadTypeFlag{message.TerminateSession}, wantClosed: true,
		},
		{
			name: "stops when the terminate flag cannot be sent", agentVersion: newAgent, flagErr: errFlagFailed,
			wantFlags: []message.PayloadTypeFlag{message.TerminateSession}, wantErr: errFlagFailed,
		},
		{
			name: "returns a failure to close the stream", agentVersion: newAgent, closeErr: errCloseFailed,
			wantFlags: []message.PayloadTypeFlag{message.TerminateSession}, wantClosed: true, wantErr: errCloseFailed,
		},
		{name: "terminates the session on an old agent", agentVersion: oldAgent, wantTerminated: 1},
		{name: "terminates the session when the agent version is invalid", agentVersion: "invalid", wantTerminated: 1},
		{
			name: "returns a failure to terminate the session", agentVersion: oldAgent, terminateErr: errTerminateFailed,
			wantTerminated: 1, wantErr: errTerminateFailed,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			sess := &recordingSession{agentVersion: tc.agentVersion, flagErr: tc.flagErr, terminateErr: tc.terminateErr}
			stream := &closeRecorder{closeErr: tc.closeErr}
			p := &BasicPortForwarding{stream: stream, session: sess, logger: log.NewMockLog()}

			err := p.terminate(context.Background())

			require.ErrorIs(t, err, tc.wantErr)
			assert.Equal(t, tc.wantFlags, sess.flags)
			assert.Equal(t, tc.wantTerminated, sess.terminated)
			assert.Equal(t, tc.wantClosed, stream.closed)
		})
	}
}
