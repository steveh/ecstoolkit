package portsession

import (
	"context"
	"os"
	"testing"

	"github.com/steveh/ecstoolkit/log"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStandardStreamForwardingReadStream(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		sendErr  error
		wantSent []string
		wantErr  error
	}{
		{
			name:     "forwards input and ends cleanly at EOF",
			wantSent: []string{"hello"},
		},
		{
			name:     "stops when forwarding input fails",
			sendErr:  errSendFailed,
			wantSent: []string{"hello"},
			wantErr:  errSendFailed,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			reader, writer, err := os.Pipe()
			require.NoError(t, err)
			t.Cleanup(func() { _ = reader.Close() })

			_, err = writer.WriteString("hello")
			require.NoError(t, err)
			require.NoError(t, writer.Close())

			sess := &recordingSession{sendErr: tc.sendErr}
			p := &StandardStreamForwarding{inputStream: reader, session: sess, logger: log.NewMockLog()}

			err = p.ReadStream(context.Background())

			require.ErrorIs(t, err, tc.wantErr)
			assert.Equal(t, tc.wantSent, sess.sent)
		})
	}
}
