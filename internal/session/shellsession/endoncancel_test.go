package shellsession

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/steveh/ecstoolkit/internal/message"
	"github.com/steveh/ecstoolkit/internal/session"
	"github.com/steveh/ecstoolkit/internal/session/sessionutil"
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

// endRecorder is a streamsSession that records how the session was ended.
type endRecorder struct {
	*streamsSession

	terminateCtxErrs []error
	closed           int
}

func (r *endRecorder) TerminateSession(ctx context.Context) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.terminateCtxErrs = append(r.terminateCtxErrs, ctx.Err())

	return nil
}

func (r *endRecorder) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.closed++

	return nil
}

func (r *endRecorder) ended() ([]error, int) {
	r.mu.Lock()
	defer r.mu.Unlock()

	return r.terminateCtxErrs, r.closed
}

// runShell starts SetSessionHandlers on stdin and waits until it has sent the terminal size.
func runShell(t *testing.T, ctx context.Context, stdin io.Reader) (*endRecorder, <-chan error) {
	t.Helper()

	sess := &endRecorder{streamsSession: &streamsSession{}}

	s, err := NewShellSession(slog.New(slog.DiscardHandler), sess, sessionutil.IO{Stdin: stdin, Stdout: io.Discard})
	require.NoError(t, err)

	done := make(chan error, 1)

	go func() { done <- s.SetSessionHandlers(ctx) }()

	require.Eventually(t, func() bool { return len(sess.recorded()) > 0 }, time.Second, time.Millisecond)

	return sess, done
}

func TestShellSessionEndsOnCancel(t *testing.T) {
	t.Parallel()

	t.Run("terminates on a live context, stops and returns context.Canceled", func(t *testing.T) {
		t.Parallel()

		stdin, w := io.Pipe()

		t.Cleanup(func() { _ = w.Close() })

		ctx, cancel := context.WithCancel(t.Context())
		sess, done := runShell(t, ctx, stdin)

		cancel()

		require.ErrorIs(t, <-done, context.Canceled)

		terminated, closed := sess.ended()
		assert.Equal(t, []error{nil}, terminated)
		assert.Equal(t, 1, closed)
	})

	t.Run("stays open after stdin ends, until it is stopped", func(t *testing.T) {
		t.Parallel()

		sess := &endRecorder{streamsSession: &streamsSession{}}

		s, err := NewShellSession(slog.New(slog.DiscardHandler), sess, sessionutil.IO{Stdin: strings.NewReader(""), Stdout: io.Discard})
		require.NoError(t, err)

		done := make(chan error, 1)

		go func() { done <- s.SetSessionHandlers(t.Context()) }()

		// The size and the end of input have both been sent, so stdin has ended.
		require.Eventually(t, func() bool { return len(sess.recorded()) == 2 }, time.Second, time.Millisecond)

		select {
		case err := <-done:
			require.Failf(t, "session ended when stdin ended", "returned %v", err)
		case <-time.After(50 * time.Millisecond):
		}

		// The agent closing the channel calls Stop.
		require.NoError(t, s.Stop())
		require.NoError(t, <-done)

		terminated, closed := sess.ended()
		assert.Empty(t, terminated)
		assert.Equal(t, 1, closed)
	})

	t.Run("does not terminate when the session ends on its own error", func(t *testing.T) {
		t.Parallel()

		stdin, w := io.Pipe()
		sess, done := runShell(t, t.Context(), stdin)

		require.NoError(t, w.CloseWithError(errMock))

		err := <-done
		require.ErrorIs(t, err, errMock)
		require.NotErrorIs(t, err, context.Canceled)

		terminated, closed := sess.ended()
		assert.Empty(t, terminated)
		assert.Zero(t, closed)
	})
}
