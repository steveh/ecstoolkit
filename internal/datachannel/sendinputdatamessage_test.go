package datachannel

import (
	"testing"

	communicatorMocks "github.com/steveh/ecstoolkit/internal/communicator/mocks"
	"github.com/steveh/ecstoolkit/internal/encryption/mocks"
	"github.com/steveh/ecstoolkit/internal/message"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestSendInputDataMessageWithEncryption(t *testing.T) {
	t.Parallel()

	t.Run("sends the encrypted payload", func(t *testing.T) {
		t.Parallel()

		mockWsChannel := &communicatorMocks.IWebSocketChannel{}
		dataChannel := getDataChannel(t, mockWsChannel)

		encrypter := &mocks.IEncrypter{}
		encrypter.On("Encrypt", mockPayload()).Return([]byte("ciphertext"), nil)
		dataChannel.encryption = encrypter
		dataChannel.encryptionEnabled = true

		var sent []byte

		mockWsChannel.On("SendMessage", mock.Anything, mock.Anything).
			Run(func(args mock.Arguments) { sent, _ = args.Get(0).([]byte) }).
			Return(nil)

		err := dataChannel.SendInputDataMessage(t.Context(), message.Output, mockPayload())
		require.NoError(t, err)

		var got message.ClientMessage
		require.NoError(t, got.DeserializeClientMessage(sent))
		assert.Equal(t, []byte("ciphertext"), got.Payload)
	})

	t.Run("returns the encryption error without sending", func(t *testing.T) {
		t.Parallel()

		mockWsChannel := &communicatorMocks.IWebSocketChannel{}
		dataChannel := getDataChannel(t, mockWsChannel)

		encrypter := &mocks.IEncrypter{}
		encrypter.On("Encrypt", mock.Anything).Return(nil, errMock)
		dataChannel.encryption = encrypter
		dataChannel.encryptionEnabled = true

		err := dataChannel.SendInputDataMessage(t.Context(), message.Output, mockPayload())

		require.ErrorIs(t, err, errMock)
		mockWsChannel.AssertNotCalled(t, "SendMessage", mock.Anything, mock.Anything)
		assert.Zero(t, dataChannel.streamDataSequenceNumber.Load())
	})
}
