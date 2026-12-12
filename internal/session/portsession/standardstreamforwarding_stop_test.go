package portsession

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStandardStreamForwardingStop(t *testing.T) {
	t.Parallel()

	newPipe := func(t *testing.T) (*os.File, *os.File) {
		t.Helper()

		r, w, err := os.Pipe()
		require.NoError(t, err)

		t.Cleanup(func() {
			_ = r.Close()
			_ = w.Close()
		})

		return r, w
	}

	t.Run("closes both streams", func(t *testing.T) {
		t.Parallel()

		in, _ := newPipe(t)
		_, out := newPipe(t)
		p := &StandardStreamForwarding{inputStream: in, outputStream: out}

		require.NoError(t, p.Stop())

		_, err := in.Read(make([]byte, 1))
		require.ErrorIs(t, err, os.ErrClosed)

		_, err = out.WriteString("x")
		require.ErrorIs(t, err, os.ErrClosed)
	})

	t.Run("reports a failure to close the input stream and still closes the output stream", func(t *testing.T) {
		t.Parallel()

		in, _ := newPipe(t)
		_, out := newPipe(t)
		require.NoError(t, in.Close())

		p := &StandardStreamForwarding{inputStream: in, outputStream: out}

		err := p.Stop()

		require.ErrorContains(t, err, "closing input stream")
		assert.NotContains(t, err.Error(), "closing output stream")

		_, err = out.WriteString("x")
		require.ErrorIs(t, err, os.ErrClosed)
	})

	t.Run("reports a failure to close the output stream", func(t *testing.T) {
		t.Parallel()

		in, _ := newPipe(t)
		_, out := newPipe(t)
		require.NoError(t, out.Close())

		p := &StandardStreamForwarding{inputStream: in, outputStream: out}

		err := p.Stop()

		require.ErrorContains(t, err, "closing output stream")
		assert.NotContains(t, err.Error(), "closing input stream")
	})
}
