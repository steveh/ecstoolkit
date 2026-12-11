package datachannel

import (
	"context"
	"errors"
	"io"
	"testing"

	communicatorMocks "github.com/steveh/ecstoolkit/communicator/mocks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var errReadFailed = errors.New("read failed")

func TestReadLoop(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		reads       []error
		wantErr     error
		wantRecons  int
		wantCloses  int
		wantHandled int
	}{
		{
			name:       "carries on reading after a successful reconnect",
			reads:      []error{errReadFailed, io.EOF},
			wantErr:    io.EOF,
			wantRecons: 1,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ws := &communicatorMocks.IWebSocketChannel{}
			for _, err := range tc.reads {
				ws.On("ReadMessage").Return(nil, err).Once()
			}

			ws.On("GetStreamURL").Return("wss://example.invalid")
			ws.On("Close").Return(nil)

			dataChannel := getDataChannel(t, ws)

			handled := 0

			dataChannel.RegisterIncomingMessageHandler(func([]byte) { handled++ })

			recons := 0
			err := dataChannel.readLoop(context.Background(), func() error {
				recons++

				return nil
			})

			require.ErrorIs(t, err, tc.wantErr)
			assert.Equal(t, tc.wantRecons, recons, "reconnects")
			assert.Equal(t, tc.wantHandled, handled, "messages handled")
			ws.AssertNumberOfCalls(t, "Close", tc.wantCloses)
		})
	}
}
