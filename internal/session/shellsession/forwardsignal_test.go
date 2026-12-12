package shellsession

import (
	"context"
	"syscall"
	"testing"

	"github.com/steveh/ecstoolkit/internal/message"
	"github.com/steveh/ecstoolkit/internal/session"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// sendRecorder records the input data ShellSession sends to the agent.
type sendRecorder struct {
	session.ISessionTypeSupport

	sent    [][]byte
	sendErr error
}

func (r *sendRecorder) SendInputDataMessage(_ context.Context, _ message.PayloadType, data []byte) error {
	// Copy, because callers reuse their buffer for the next read.
	r.sent = append(r.sent, append([]byte(nil), data...))

	return r.sendErr
}

func TestForwardSignal(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		sig      syscall.Signal
		sendErr  error
		wantSent [][]byte
		wantErr  error
	}{
		{name: "sends Ctrl+C for SIGINT", sig: syscall.SIGINT, wantSent: [][]byte{{'\003'}}},
		{name: "sends Ctrl+Z for SIGTSTP", sig: syscall.SIGTSTP, wantSent: [][]byte{{'\032'}}},
		{name: "ignores a signal with no terminal byte", sig: syscall.SIGHUP},
		{name: "returns the send error", sig: syscall.SIGQUIT, sendErr: errMock, wantSent: [][]byte{{'\x1c'}}, wantErr: errMock},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			rec := &sendRecorder{sendErr: tc.sendErr}
			s := &ShellSession{session: rec}

			err := s.forwardSignal(t.Context(), tc.sig)

			require.ErrorIs(t, err, tc.wantErr)
			assert.Equal(t, tc.wantSent, rec.sent)
		})
	}
}
