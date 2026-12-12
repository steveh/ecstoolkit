package portsession

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/steveh/ecstoolkit/internal/message"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ctxRecordingSession is a recordingSession that also records whether the
// context given to the terminate flag and to TerminateSession was already done.
type ctxRecordingSession struct {
	*recordingSession

	ctxErrs []error
}

func (s *ctxRecordingSession) SendFlag(ctx context.Context, flag message.PayloadTypeFlag) error {
	if flag == message.TerminateSession {
		s.recordCtx(ctx)
	}

	return s.recordingSession.SendFlag(ctx, flag)
}

func (s *ctxRecordingSession) TerminateSession(ctx context.Context) error {
	s.recordCtx(ctx)

	return s.recordingSession.TerminateSession(ctx)
}

func (s *ctxRecordingSession) recordCtx(ctx context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.ctxErrs = append(s.ctxErrs, ctx.Err())
}

// blockingPortSession reads until ctx is done or Stop is called, and records terminate.
type blockingPortSession struct {
	stubPortSession

	stopped       chan struct{}
	terminateErrs chan error
}

func (s blockingPortSession) ReadStream(ctx context.Context) error {
	if s.readErr != nil {
		return s.readErr
	}

	<-s.stopped

	return nil
}

func (s blockingPortSession) terminate(ctx context.Context) error {
	s.terminateErrs <- ctx.Err()

	close(s.stopped)

	return nil
}

// readStarted closes started when ReadStream begins, after InitializeStreams has set up the streams.
type readStarted struct {
	IPortSession

	started chan struct{}
}

func (r readStarted) ReadStream(ctx context.Context) error {
	close(r.started)

	return r.IPortSession.ReadStream(ctx)
}

// cancelOnceReading runs SetSessionHandlers on p and cancels its context once ReadStream begins.
func cancelOnceReading(t *testing.T, p IPortSession) error {
	t.Helper()

	started := make(chan struct{})
	ctx, cancel := context.WithCancel(t.Context())

	go func() {
		<-started
		cancel()
	}()

	return setSessionHandlers(t, ctx, readStarted{p, started})
}

// setSessionHandlers runs SetSessionHandlers on p and fails when it does not return within two seconds.
func setSessionHandlers(t *testing.T, ctx context.Context, p IPortSession) error {
	t.Helper()

	s := PortSession{session: versionOnlySession{}, portSessionType: p, logger: slog.New(slog.DiscardHandler)}

	done := make(chan error, 1)

	go func() { done <- s.SetSessionHandlers(ctx) }()

	select {
	case err := <-done:
		return err
	case <-time.After(2 * time.Second):
		require.FailNow(t, "SetSessionHandlers did not return")

		return nil
	}
}

func TestPortSessionEndsOnCancel(t *testing.T) {
	t.Parallel()

	t.Run("terminates on a live context and returns context.Canceled", func(t *testing.T) {
		t.Parallel()

		p := blockingPortSession{stopped: make(chan struct{}), terminateErrs: make(chan error, 2)}

		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		require.ErrorIs(t, setSessionHandlers(t, ctx, p), context.Canceled)
		require.NoError(t, <-p.terminateErrs)
		assert.Empty(t, p.terminateErrs, "terminated more than once")
	})

	t.Run("does not terminate when the session ends on its own error", func(t *testing.T) {
		t.Parallel()

		p := blockingPortSession{readErr: errRead, terminateErrs: make(chan error, 1)}

		err := setSessionHandlers(t, t.Context(), p)

		require.ErrorIs(t, err, errRead)
		require.NotErrorIs(t, err, context.Canceled)
		assert.Empty(t, p.terminateErrs)
	})

	t.Run("mux sends the terminate flag on a live context and stops", func(t *testing.T) {
		t.Parallel()

		sess := &ctxRecordingSession{recordingSession: &recordingSession{}}
		p := &MuxPortForwarding{
			sessionID:      t.Name(),
			portParameters: PortParameters{LocalConnectionType: "tcp"},
			session:        sess,
			logger:         slog.New(slog.DiscardHandler),
		}

		require.ErrorIs(t, cancelOnceReading(t, p), context.Canceled)
		assert.Equal(t, []message.PayloadTypeFlag{message.TerminateSession}, sess.flags)
		assert.Equal(t, []error{nil}, sess.ctxErrs)
		assert.NoFileExists(t, p.socketFile)
	})
}
