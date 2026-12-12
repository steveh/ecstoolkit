package sessionutil

import (
	"bytes"
	"errors"
	"log/slog"
	"testing"

	"github.com/steveh/ecstoolkit/log"
	"github.com/steveh/ecstoolkit/message"
	"github.com/stretchr/testify/assert"
)

var errWriteFailed = errors.New("write failed")

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errWriteFailed }

func TestDisplayModeWriteMessage(t *testing.T) {
	t.Parallel()

	t.Run("writes the payload without logging", func(t *testing.T) {
		t.Parallel()

		var out, logs bytes.Buffer

		d := NewDisplayMode(log.NewSlogger(slog.New(slog.NewTextHandler(&logs, nil))))

		d.writeMessage(&out, message.ClientMessage{Payload: []byte("hello")})

		assert.Equal(t, "hello", out.String())
		assert.Empty(t, logs.String())
	})

	t.Run("logs a failure to write", func(t *testing.T) {
		t.Parallel()

		var logs bytes.Buffer

		d := NewDisplayMode(log.NewSlogger(slog.New(slog.NewTextHandler(&logs, nil))))

		d.writeMessage(failingWriter{}, message.ClientMessage{Payload: []byte("hello")})

		assert.Contains(t, logs.String(), "write failed")
	})
}
