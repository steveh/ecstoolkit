package datachannel

import (
	"context"
	"encoding/json"
	"testing"

	communicatorMocks "github.com/steveh/ecstoolkit/internal/communicator/mocks"
	"github.com/steveh/ecstoolkit/internal/message"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestHandleHandshakeRequestOutputMessage(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name             string
		ackErr           error
		wantAgentVersion string
	}{
		{name: "acknowledges, then handles the request", wantAgentVersion: "10.0.0.1"},
		{name: "stops when the acknowledgement fails", ackErr: errSendFailed},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ws := &communicatorMocks.IWebSocketChannel{}
			ws.On("SendMessage", mock.Anything, mock.Anything).Return(tc.ackErr)

			dataChannel := getDataChannel(t, ws)

			payload, err := json.Marshal(message.HandshakeRequestPayload{AgentVersion: "10.0.0.1"})
			require.NoError(t, err)

			clientMessage := getClientMessage(0, message.OutputStreamMessage, uint32(message.HandshakeRequestPayloadType), payload)

			err = dataChannel.handleHandshakeRequestOutputMessage(context.Background(), clientMessage)

			require.ErrorIs(t, err, tc.ackErr)
			assert.Equal(t, tc.wantAgentVersion, dataChannel.GetAgentVersion())
		})
	}
}
