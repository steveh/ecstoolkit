package datachannel

import (
	"testing"

	"github.com/gorilla/websocket"
	communicatorMocks "github.com/steveh/ecstoolkit/internal/communicator/mocks"
	"github.com/steveh/ecstoolkit/internal/message"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestSendFlagSendsTheFlagAsABigEndianPayload(t *testing.T) {
	t.Parallel()

	mockWsChannel := &communicatorMocks.IWebSocketChannel{}
	dataChannel := getDataChannel(t, mockWsChannel)

	var sent []byte

	mockWsChannel.On("SendMessage", mock.Anything, websocket.BinaryMessage).
		Run(func(args mock.Arguments) { sent, _ = args.Get(0).([]byte) }).
		Return(nil)

	err := dataChannel.SendFlag(t.Context(), message.TerminateSession)
	require.NoError(t, err)

	var got message.ClientMessage
	require.NoError(t, got.DeserializeClientMessage(sent))
	assert.Equal(t, uint32(message.Flag), got.PayloadType)
	assert.Equal(t, []byte{0, 0, 0, 2}, got.Payload)
}
