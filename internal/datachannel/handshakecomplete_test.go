package datachannel

import (
	"testing"

	communicatorMocks "github.com/steveh/ecstoolkit/internal/communicator/mocks"
	"github.com/steveh/ecstoolkit/internal/message"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestHandleHandshakeCompleteOutputMessage(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		sessionType string
		payload     string
		wantErr     bool
		wantSet     []bool
	}{
		{name: "acknowledges and reports the session type as set", sessionType: "Port", payload: `{"CustomerMessage":"hi"}`, wantSet: []bool{true}},
		{name: "reports the session type as unset", payload: `{}`, wantSet: []bool{false}},
		{name: "fails on a payload it cannot read", sessionType: "Port", payload: `not json`, wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ws := &communicatorMocks.IWebSocketChannel{}
			ws.On("SendMessage", mock.Anything, mock.Anything).Return(nil)

			dataChannel := getDataChannel(t, ws)
			dataChannel.sessionType = tc.sessionType

			clientMessage := getClientMessage(0, message.OutputStreamMessage, uint32(message.HandshakeCompletePayloadType), []byte(tc.payload))

			err := dataChannel.handleHandshakeCompleteOutputMessage(t.Context(), clientMessage)

			if tc.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}

			var set []bool

			select {
			case v := <-dataChannel.isSessionTypeSet:
				set = append(set, v)
			default:
			}

			assert.Equal(t, tc.wantSet, set, "session type signals")
			ws.AssertNumberOfCalls(t, "SendMessage", 1)
		})
	}
}
