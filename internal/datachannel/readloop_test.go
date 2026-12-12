package datachannel

import (
	"context"
	"errors"
	"io"
	"testing"

	communicatorMocks "github.com/steveh/ecstoolkit/internal/communicator/mocks"
	"github.com/steveh/ecstoolkit/internal/message"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

var (
	errReadFailed      = errors.New("read failed")
	errReconnectFailed = errors.New("reconnect failed")
	errTokenFailed     = errors.New("token failed")
)

type read struct {
	msg []byte
	err error
}

func TestReadLoop(t *testing.T) {
	t.Parallel()

	published := getClientMessage(0, message.StartPublicationMessage, 0, []byte("p"))

	publishedBytes, err := published.SerializeClientMessage()
	require.NoError(t, err)

	tests := []struct {
		name         string
		reads        []read
		reconnectErr error
		wantErr      error
		wantRecons   int
		wantCloses   int
		wantHandled  int
	}{
		{
			name:       "carries on reading after a successful reconnect",
			reads:      []read{{err: errReadFailed}, {err: io.EOF}},
			wantErr:    io.EOF,
			wantRecons: 1,
		},
		{
			name:        "hands each message to the handlers",
			reads:       []read{{msg: publishedBytes}, {msg: publishedBytes}, {err: io.EOF}},
			wantErr:     io.EOF,
			wantHandled: 2,
		},
		{
			name:         "closes the channel when reconnecting fails",
			reads:        []read{{err: errReadFailed}},
			reconnectErr: errReconnectFailed,
			wantErr:      errReconnectFailed,
			wantRecons:   1,
			wantCloses:   1,
		},
		{
			name:        "closes the channel when a message cannot be handled",
			reads:       []read{{msg: []byte("bad")}},
			wantErr:     message.ErrOffsetOutside,
			wantCloses:  1,
			wantHandled: 1,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ws := &communicatorMocks.IWebSocketChannel{}
			for _, r := range tc.reads {
				ws.On("ReadMessage").Return(r.msg, r.err).Once()
			}

			ws.On("GetStreamURL").Return("wss://example.invalid")
			ws.On("Close").Return(nil)

			dataChannel := getDataChannel(t, ws)

			handled := 0

			dataChannel.RegisterIncomingMessageHandler(func([]byte) { handled++ })

			recons := 0
			err := dataChannel.readLoop(context.Background(), func() error {
				recons++

				return tc.reconnectErr
			})

			require.ErrorIs(t, err, tc.wantErr)
			assert.Equal(t, tc.wantRecons, recons, "reconnects")
			assert.Equal(t, tc.wantHandled, handled, "messages handled")
			ws.AssertNumberOfCalls(t, "Close", tc.wantCloses)
		})
	}
}

func TestReconnectWithToken(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		token     string
		streamURL string
		tokenErr  error
		openErr   error
		wantErr   error
		wantOpens int
	}{
		{name: "reopens with the new token", token: "fresh", wantOpens: 1},
		{name: "reopens with the new stream URL", token: "fresh", streamURL: "wss://example.invalid/new", wantOpens: 1},
		{name: "fails when the token cannot be fetched", tokenErr: errTokenFailed, wantErr: errTokenFailed},
		{name: "times out when the token is empty", wantErr: ErrTimedOut},
		{name: "fails when reopening fails", token: "fresh", openErr: errOpenFailed, wantErr: errOpenFailed, wantOpens: 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ws := &communicatorMocks.IWebSocketChannel{}
			ws.On("SetChannelToken", tc.token).Return()
			ws.On("SetStreamURL", tc.streamURL).Return()
			ws.On("Close").Return(nil)
			ws.On("Open").Return(tc.openErr)
			ws.On("GetChannelToken").Return(tc.token)
			ws.On("GetStreamURL").Return("wss://example.invalid")
			ws.On("SendMessage", mock.Anything, mock.Anything).Return(nil)

			dataChannel := getDataChannel(t, ws)

			err := dataChannel.reconnectWithToken(context.Background(), func(context.Context) (string, string, error) {
				return tc.token, tc.streamURL, tc.tokenErr
			})

			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
			} else {
				require.NoError(t, err)
				ws.AssertCalled(t, "SetChannelToken", tc.token)
			}

			ws.AssertNumberOfCalls(t, "Open", tc.wantOpens)

			if tc.streamURL == "" {
				ws.AssertNotCalled(t, "SetStreamURL", mock.Anything)
			} else {
				ws.AssertCalled(t, "SetStreamURL", tc.streamURL)
			}
		})
	}
}
