package portsession

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"sync"
	"testing"

	"github.com/steveh/ecstoolkit/internal/message"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var (
	errFlagFailed = errors.New("flag failed")
	errSendFailed = errors.New("send failed")
)

// recordingSession records what ReadStream sends to the agent.
type recordingSession struct {
	mu      sync.Mutex
	sent    []string
	flags   []message.PayloadTypeFlag
	flagErr error
	sendErr error

	agentVersion string
	terminateErr error
	terminated   int
}

func (s *recordingSession) SendFlag(_ context.Context, flag message.PayloadTypeFlag) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.flags = append(s.flags, flag)

	return s.flagErr
}

func (s *recordingSession) SendInputDataMessage(_ context.Context, _ message.PayloadType, data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.sent = append(s.sent, string(data))

	return s.sendErr
}

func (s *recordingSession) GetAgentVersion() string { return s.agentVersion }

func (s *recordingSession) TerminateSession(_ context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.terminated++

	return s.terminateErr
}

func (s *recordingSession) GetTargetID() string  { return "" }
func (s *recordingSession) GetSessionID() string { return "" }

// connWithData returns a connection that yields data and then EOF.
func connWithData(t *testing.T, data string) net.Conn {
	t.Helper()

	client, server := net.Pipe()

	go func() {
		_, _ = server.Write([]byte(data))
		_ = server.Close()
	}()

	return client
}

func TestBasicPortForwardingReadStream(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		flagErr   error
		sendErr   error
		wantSent  []string
		wantFlags []message.PayloadTypeFlag
		wantErr   error
	}{
		{
			name:      "forwards data and reconnects after the client disconnects",
			wantSent:  []string{"hello", "again"},
			wantFlags: []message.PayloadTypeFlag{message.DisconnectToPort, message.DisconnectToPort},
			wantErr:   errAcceptFailed,
		},
		{
			name:     "stops when forwarding data fails",
			sendErr:  errSendFailed,
			wantSent: []string{"hello"},
			wantErr:  errSendFailed,
		},
		{
			name:      "stops when the disconnect flag cannot be sent",
			flagErr:   errFlagFailed,
			wantSent:  []string{"hello"},
			wantFlags: []message.PayloadTypeFlag{message.DisconnectToPort},
			wantErr:   errFlagFailed,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			sess := &recordingSession{flagErr: tc.flagErr, sendErr: tc.sendErr}
			accepts := 0
			p := &BasicPortForwarding{
				stream:  connWithData(t, "hello"),
				session: sess,
				logger:  slog.New(slog.DiscardHandler),
				acceptConnection: func(_ net.Listener) (net.Conn, error) {
					accepts++
					if accepts == 1 {
						return connWithData(t, "again"), nil
					}

					return nil, errAcceptFailed
				},
			}

			err := p.ReadStream(context.Background())

			require.ErrorIs(t, err, tc.wantErr)
			assert.Equal(t, tc.wantSent, sess.sent)
			assert.Equal(t, tc.wantFlags, sess.flags)
		})
	}
}
