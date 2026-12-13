package portsession

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// bufferStream reads from a fixed string, records writes, and closes without error.
type bufferStream struct {
	io.Reader

	written bytes.Buffer
}

func (s *bufferStream) Write(p []byte) (int, error) {
	return s.written.Write(p) //nolint:wrapcheck // bytes.Buffer.Write never returns an error
}

func (s *bufferStream) Close() error { return nil }

func TestHandleDataTransferWhenBothSidesReachEOF(t *testing.T) {
	t.Parallel()

	dst := &bufferStream{Reader: strings.NewReader("from dst")}
	src := &bufferStream{Reader: strings.NewReader("from src")}

	require.NoError(t, handleDataTransfer(context.Background(), dst, src))
	require.Equal(t, "from src", dst.written.String())
	require.Equal(t, "from dst", src.written.String())
}
