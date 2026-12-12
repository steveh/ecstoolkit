package shellsession

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/steveh/ecstoolkit/log"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestForwardInput(t *testing.T) {
	t.Parallel()

	t.Run("sends what it reads and reports the end of input", func(t *testing.T) {
		t.Parallel()

		rec := &sendRecorder{}
		s := &ShellSession{session: rec, logger: log.NewMockLog()}

		err := s.forwardInput(t.Context(), strings.NewReader("ls\n"))

		require.ErrorIs(t, err, io.EOF)
		require.ErrorContains(t, err, "reading from stdin")
		assert.Equal(t, [][]byte{[]byte("ls\n")}, rec.sent)
	})

	t.Run("reports a failure to send", func(t *testing.T) {
		t.Parallel()

		rec := &sendRecorder{sendErr: errMock}
		s := &ShellSession{session: rec, logger: log.NewMockLog()}

		require.ErrorIs(t, s.forwardInput(t.Context(), strings.NewReader("ls\n")), errMock)
	})

	t.Run("returns nil when cancelled while waiting for input", func(t *testing.T) {
		t.Parallel()

		in, out := io.Pipe()

		t.Cleanup(func() { _ = out.Close() })

		ctx, cancel := context.WithCancel(t.Context())
		time.AfterFunc(20*time.Millisecond, cancel)

		s := &ShellSession{session: &sendRecorder{}, logger: log.NewMockLog()}

		require.NoError(t, s.forwardInput(ctx, in))
	})
}
