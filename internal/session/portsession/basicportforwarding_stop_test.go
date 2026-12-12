package portsession

import (
	"context"
	"log/slog"
	"net"
	"testing"
	"time"

	"github.com/steveh/ecstoolkit/internal/message"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// returnsWithin fails the test when fn does not return within a second.
func returnsWithin(t *testing.T, fn func() error) error {
	t.Helper()

	done := make(chan error, 1)

	go func() { done <- fn() }()

	select {
	case err := <-done:
		return err
	case <-time.After(time.Second):
		require.FailNow(t, "did not return within a second")

		return nil
	}
}

func TestBasicPortForwardingStop(t *testing.T) {
	t.Parallel()

	t.Run("closes the stream while ReadStream waits for data", func(t *testing.T) {
		t.Parallel()

		client, server := net.Pipe()

		t.Cleanup(func() { _ = server.Close() })

		p := &BasicPortForwarding{
			stream:           client,
			session:          &recordingSession{},
			logger:           slog.New(slog.DiscardHandler),
			acceptConnection: func(net.Listener) (net.Conn, error) { return nil, errAcceptFailed },
		}

		sess := p.session.(*recordingSession) //nolint:forcetypeassert // set above

		read := make(chan error, 1)

		go func() { read <- p.ReadStream(context.Background()) }()

		// Once data is forwarded, ReadStream is back waiting for more.
		go func() { _, _ = server.Write([]byte("hello")) }()

		require.Eventually(t, func() bool {
			sess.mu.Lock()
			defer sess.mu.Unlock()

			return len(sess.sent) == 1
		}, time.Second, time.Millisecond)

		require.NoError(t, returnsWithin(t, p.Stop))
		require.ErrorIs(t, <-read, errAcceptFailed)
	})

	t.Run("closes the listener while InitializeStreams waits for a client", func(t *testing.T) {
		t.Parallel()

		p := NewBasicPortForwarding(&recordingSession{}, PortParameters{}, slog.New(slog.DiscardHandler))

		initialized := make(chan error, 1)

		go func() { initialized <- p.InitializeStreams(context.Background(), "") }()

		require.Eventually(t, func() bool {
			p.mu.Lock()
			defer p.mu.Unlock()

			return p.listener != nil
		}, time.Second, time.Millisecond)

		require.NoError(t, returnsWithin(t, p.Stop))
		require.ErrorIs(t, <-initialized, net.ErrClosed)
	})
}

func TestBasicPortForwardingEndsOnCancel(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name           string
		agentVersion   string
		wantFlags      []message.PayloadTypeFlag
		wantTerminated int
	}{
		// Stop closes the stream, so ReadStream then sends DisconnectToPort as it does for any closed client.
		{
			name: "sends the terminate flag on a live context", agentVersion: "3.0.0.0",
			wantFlags: []message.PayloadTypeFlag{message.TerminateSession, message.DisconnectToPort},
		},
		{
			name: "calls TerminateSession on a live context for an old agent", agentVersion: "2.3.0.0",
			wantFlags: []message.PayloadTypeFlag{message.DisconnectToPort}, wantTerminated: 1,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			client, server := net.Pipe()

			t.Cleanup(func() { _ = server.Close() })

			sess := &ctxRecordingSession{recordingSession: &recordingSession{agentVersion: tc.agentVersion}}
			p := NewBasicPortForwarding(sess, PortParameters{}, slog.New(slog.DiscardHandler))
			accepted := false
			p.acceptConnection = func(net.Listener) (net.Conn, error) {
				if accepted {
					return nil, net.ErrClosed
				}

				accepted = true

				return client, nil
			}

			require.ErrorIs(t, cancelOnceReading(t, p), context.Canceled)
			assert.Equal(t, tc.wantFlags, sess.flags)
			assert.Equal(t, tc.wantTerminated, sess.terminated)
			assert.Equal(t, []error{nil}, sess.ctxErrs)
		})
	}
}
