package portsession

import (
	"errors"
	"net"
	"testing"

	"github.com/steveh/ecstoolkit/internal/message"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var errWriteFailed = errors.New("write failed")

// writeRecorder records what is written and returns writeErr.
type writeRecorder struct {
	net.Conn

	written  []byte
	writeErr error
}

func (w *writeRecorder) Write(b []byte) (int, error) {
	if w.writeErr != nil {
		return 0, w.writeErr
	}

	w.written = append(w.written, b...)

	return len(b), nil
}

func TestBasicPortForwardingWriteStream(t *testing.T) {
	t.Parallel()

	t.Run("writes the payload to the stream", func(t *testing.T) {
		t.Parallel()

		stream := &writeRecorder{}
		p := &BasicPortForwarding{stream: stream}

		err := p.WriteStream(message.ClientMessage{Payload: []byte("hello")})

		require.NoError(t, err)
		assert.Equal(t, []byte("hello"), stream.written)
	})

	t.Run("returns a failure to write", func(t *testing.T) {
		t.Parallel()

		p := &BasicPortForwarding{stream: &writeRecorder{writeErr: errWriteFailed}}

		err := p.WriteStream(message.ClientMessage{Payload: []byte("hello")})

		require.ErrorIs(t, err, errWriteFailed)
	})
}
