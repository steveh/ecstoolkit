package shellsession

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"os"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/steveh/ecstoolkit/internal/datachannel"
	"github.com/steveh/ecstoolkit/internal/message"
	"github.com/steveh/ecstoolkit/internal/session"
	"github.com/steveh/ecstoolkit/internal/session/sessionutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// streamsSession is the session NewShellSession registers with, recording what is sent to the agent.
type streamsSession struct {
	session.ISessionSupport

	mu   sync.Mutex
	sent [][]byte
}

func (s *streamsSession) SendInputDataMessage(_ context.Context, _ message.PayloadType, data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.sent = append(s.sent, append([]byte(nil), data...))

	return nil
}

func (*streamsSession) RegisterOutputStreamHandler(datachannel.OutputStreamDataMessageHandler, bool) {
}
func (*streamsSession) RegisterIncomingMessageHandler(datachannel.IncomingMessageHandler) {}
func (*streamsSession) RegisterStopHandler(datachannel.StopHandler)                       {}
func (*streamsSession) TerminateSession(context.Context) error                            { return nil }

func (s *streamsSession) recorded() [][]byte {
	s.mu.Lock()
	defer s.mu.Unlock()

	return append([][]byte(nil), s.sent...)
}

func newStreamsShellSession(t *testing.T, streams sessionutil.IO) (*ShellSession, *streamsSession) {
	t.Helper()

	sess := &streamsSession{}

	s, err := NewShellSession(slog.New(slog.DiscardHandler), sess, streams)
	require.NoError(t, err)

	return s, sess
}

func TestShellSessionStreams(t *testing.T) {
	t.Parallel()

	t.Run("forwards input and writes escape help to the given streams", func(t *testing.T) {
		t.Parallel()

		var out bytes.Buffer

		s, sess := newStreamsShellSession(t, sessionutil.IO{Stdin: bytes.NewBufferString("ls\n~?"), Stdout: &out})

		err := s.handleKeyboardInput(t.Context())

		require.ErrorIs(t, err, io.EOF)
		assert.Equal(t, [][]byte{[]byte("ls\n")}, sess.recorded())
		assert.Equal(t, escapeHelp, out.String())
	})

	t.Run("sends the default size once when stdin is not a terminal", func(t *testing.T) {
		t.Parallel()

		var logs bytes.Buffer

		sess := &streamsSession{}
		s, err := NewShellSession(slog.New(slog.NewTextHandler(&logs, nil)), sess, sessionutil.IO{Stdin: &bytes.Buffer{}, Stdout: io.Discard})
		require.NoError(t, err)

		s.terminalSizer = func(int) (int, int, error) {
			t.Error("terminal size read without a terminal")

			return 0, 0, nil
		}

		require.NoError(t, s.sendSizeIfChanged(t.Context()))
		require.NoError(t, s.sendSizeIfChanged(t.Context()))

		assert.Equal(t, [][]byte{[]byte(`{"cols":300,"rows":100}`)}, sess.recorded())
		assert.NotContains(t, logs.String(), "level=ERROR")
	})

	t.Run("forwards an injected signal to the agent", func(t *testing.T) {
		t.Parallel()

		signals := make(chan os.Signal, 1)
		s, sess := newStreamsShellSession(t, sessionutil.IO{Stdin: &bytes.Buffer{}, Stdout: io.Discard, Signals: signals})

		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)

		go func() { done <- s.HandleControlSignals(ctx) }()

		signals <- syscall.SIGINT

		require.Eventually(t, func() bool { return len(sess.recorded()) == 1 }, time.Second, 10*time.Millisecond)
		cancel()
		require.NoError(t, <-done)
		assert.Equal(t, [][]byte{{'\003'}}, sess.recorded())
	})
}
