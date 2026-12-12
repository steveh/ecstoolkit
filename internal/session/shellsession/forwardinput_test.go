package shellsession

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestForwardInput(t *testing.T) {
	t.Parallel()

	t.Run("sends what it reads and reports the end of input", func(t *testing.T) {
		t.Parallel()

		rec := &sendRecorder{}
		s := &ShellSession{session: rec, logger: slog.New(slog.DiscardHandler)}

		err := s.forwardInput(t.Context(), strings.NewReader("ls\n"))

		require.ErrorIs(t, err, io.EOF)
		require.ErrorContains(t, err, "reading from stdin")
		assert.Equal(t, [][]byte{[]byte("ls\n")}, rec.sent)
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
