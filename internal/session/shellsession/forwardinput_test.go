package shellsession

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestForwardInput(t *testing.T) {
	t.Parallel()

	t.Run("sends what it reads, then end of input, without an error", func(t *testing.T) {
		t.Parallel()

		rec := &sendRecorder{}
		s := &ShellSession{session: rec, logger: slog.New(slog.DiscardHandler)}

		require.NoError(t, s.forwardInput(t.Context(), strings.NewReader("ls\n")))
		assert.Equal(t, [][]byte{[]byte("ls\n"), []byte("\x04")}, rec.sent)
	})

	t.Run("sends end of input when there is no input", func(t *testing.T) {
		t.Parallel()

		rec := &sendRecorder{}
		s := &ShellSession{session: rec, logger: slog.New(slog.DiscardHandler)}

		require.NoError(t, s.forwardInput(t.Context(), strings.NewReader("")))
		assert.Equal(t, [][]byte{[]byte("\x04")}, rec.sent)
	})

	t.Run("reports a failure to send end of input", func(t *testing.T) {
		t.Parallel()

		rec := &sendRecorder{sendErr: errMock}
		s := &ShellSession{session: rec, logger: slog.New(slog.DiscardHandler)}

		err := s.forwardInput(t.Context(), strings.NewReader(""))

		require.ErrorIs(t, err, errMock)
		require.ErrorContains(t, err, "sending end of input")
	})

	t.Run("reports a failure to read", func(t *testing.T) {
		t.Parallel()

		rec := &sendRecorder{}
		s := &ShellSession{session: rec, logger: slog.New(slog.DiscardHandler)}

		err := s.forwardInput(t.Context(), iotest.ErrReader(errMock))

		require.ErrorIs(t, err, errMock)
		require.ErrorContains(t, err, "reading from stdin")
		assert.Empty(t, rec.sent)
	})

	t.Run("reports a failure to send", func(t *testing.T) {
		t.Parallel()

		rec := &sendRecorder{sendErr: errMock}
		s := &ShellSession{session: rec, logger: slog.New(slog.DiscardHandler)}

		require.ErrorIs(t, s.forwardInput(t.Context(), strings.NewReader("ls\n")), errMock)
	})

	t.Run("returns nil when cancelled while waiting for input", func(t *testing.T) {
		t.Parallel()

		in, out := io.Pipe()

		t.Cleanup(func() { _ = out.Close() })

		ctx, cancel := context.WithCancel(t.Context())
		time.AfterFunc(20*time.Millisecond, cancel)

		s := &ShellSession{session: &sendRecorder{}, logger: slog.New(slog.DiscardHandler)}

		require.NoError(t, s.forwardInput(ctx, in))
	})
}
