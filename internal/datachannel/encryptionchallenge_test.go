package datachannel

import (
	"encoding/json"
	"testing"

	communicatorMocks "github.com/steveh/ecstoolkit/internal/communicator/mocks"
	"github.com/steveh/ecstoolkit/internal/encryption/mocks"
	"github.com/steveh/ecstoolkit/internal/message"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func challengeMessage(t *testing.T, challenge []byte) message.ClientMessage {
	t.Helper()

	payload, err := json.Marshal(message.EncryptionChallengeRequest{Challenge: challenge})
	require.NoError(t, err)

	return getClientMessage(0, message.OutputStreamMessage, uint32(message.EncChallengeRequest), payload)
}

func TestHandleEncryptionChallengeRequestOutputMessage(t *testing.T) {
	t.Parallel()

	t.Run("acknowledges the message and then answers the challenge", func(t *testing.T) {
		t.Parallel()

		mockWsChannel := &communicatorMocks.IWebSocketChannel{}
		dataChannel := getDataChannel(t, mockWsChannel)

		encrypter := &mocks.IEncrypter{}
		encrypter.On("Decrypt", mock.Anything).Return([]byte("plain"), nil)
		encrypter.On("Encrypt", mock.Anything).Return([]byte("to agent"), nil)
		dataChannel.encryption = encrypter

		var sentTypes []string

		mockWsChannel.On("SendMessage", mock.Anything, mock.Anything).Return(func(data []byte, _ int) error {
			var sent message.ClientMessage
			if err := sent.DeserializeClientMessage(data); err != nil {
				return err
			}

			sentTypes = append(sentTypes, sent.MessageType)

			return nil
		})

		require.NoError(t, dataChannel.handleEncryptionChallengeRequestOutputMessage(t.Context(), challengeMessage(t, []byte("from agent"))))
		assert.Equal(t, []string{message.AcknowledgeMessage, message.InputStreamMessage}, sentTypes)
	})

	t.Run("stops when the acknowledgement fails", func(t *testing.T) {
		t.Parallel()

		mockWsChannel := &communicatorMocks.IWebSocketChannel{}
		dataChannel := getDataChannel(t, mockWsChannel)

		encrypter := &mocks.IEncrypter{}
		dataChannel.encryption = encrypter

		mockWsChannel.On("SendMessage", mock.Anything, mock.Anything).Return(errMock)

		err := dataChannel.handleEncryptionChallengeRequestOutputMessage(t.Context(), challengeMessage(t, []byte("from agent")))

		require.ErrorIs(t, err, errMock)
		encrypter.AssertNotCalled(t, "Decrypt", mock.Anything)
	})

	t.Run("reports a failure to answer the challenge", func(t *testing.T) {
		t.Parallel()

		mockWsChannel := &communicatorMocks.IWebSocketChannel{}
		dataChannel := getDataChannel(t, mockWsChannel)

		encrypter := &mocks.IEncrypter{}
		encrypter.On("Decrypt", mock.Anything).Return(nil, errMock)
		dataChannel.encryption = encrypter

		mockWsChannel.On("SendMessage", mock.Anything, mock.Anything).Return(nil)

		err := dataChannel.handleEncryptionChallengeRequestOutputMessage(t.Context(), challengeMessage(t, []byte("from agent")))

		require.ErrorIs(t, err, errMock)
		require.ErrorContains(t, err, "handling encryption challenge request output message")
	})
}

func TestHandleEncryptionChallengeRequest(t *testing.T) {
	t.Parallel()

	t.Run("sends the challenge back re-encrypted with the client key", func(t *testing.T) {
		t.Parallel()

		mockWsChannel := &communicatorMocks.IWebSocketChannel{}
		dataChannel := getDataChannel(t, mockWsChannel)

		encrypter := &mocks.IEncrypter{}
		encrypter.On("Decrypt", []byte("from agent")).Return([]byte("plain"), nil)
		encrypter.On("Encrypt", []byte("plain")).Return([]byte("to agent"), nil)
		dataChannel.encryption = encrypter

		var sent message.ClientMessage

		mockWsChannel.On("SendMessage", mock.Anything, mock.Anything).Return(func(data []byte, _ int) error {
			return sent.DeserializeClientMessage(data)
		})

		require.NoError(t, dataChannel.handleEncryptionChallengeRequest(t.Context(), challengeMessage(t, []byte("from agent"))))

		var resp message.EncryptionChallengeResponse
		require.NoError(t, json.Unmarshal(sent.Payload, &resp))
		assert.Equal(t, uint32(message.EncChallengeResponse), sent.PayloadType)
		assert.Equal(t, []byte("to agent"), resp.Challenge)
	})

	t.Run("reports a failure to send the response", func(t *testing.T) {
		t.Parallel()

		mockWsChannel := &communicatorMocks.IWebSocketChannel{}
		dataChannel := getDataChannel(t, mockWsChannel)

		encrypter := &mocks.IEncrypter{}
		encrypter.On("Decrypt", mock.Anything).Return([]byte("plain"), nil)
		encrypter.On("Encrypt", mock.Anything).Return([]byte("to agent"), nil)
		dataChannel.encryption = encrypter

		mockWsChannel.On("SendMessage", mock.Anything, mock.Anything).Return(errMock)

		require.ErrorIs(t, dataChannel.handleEncryptionChallengeRequest(t.Context(), challengeMessage(t, []byte("from agent"))), errMock)
	})

	t.Run("reports a payload that is not a challenge", func(t *testing.T) {
		t.Parallel()

		dataChannel := getDataChannel(t, &communicatorMocks.IWebSocketChannel{})
		msg := getClientMessage(0, message.OutputStreamMessage, uint32(message.EncChallengeRequest), []byte("not json"))

		require.ErrorContains(t, dataChannel.handleEncryptionChallengeRequest(t.Context(), msg), "could not deserialize")
	})

	t.Run("reports a decrypt failure", func(t *testing.T) {
		t.Parallel()

		dataChannel := getDataChannel(t, &communicatorMocks.IWebSocketChannel{})

		encrypter := &mocks.IEncrypter{}
		encrypter.On("Decrypt", mock.Anything).Return(nil, errMock)
		dataChannel.encryption = encrypter

		err := dataChannel.handleEncryptionChallengeRequest(t.Context(), challengeMessage(t, []byte("from agent")))

		require.ErrorIs(t, err, errMock)
		require.ErrorContains(t, err, "decrypting challenge")
	})

	t.Run("reports an encrypt failure", func(t *testing.T) {
		t.Parallel()

		dataChannel := getDataChannel(t, &communicatorMocks.IWebSocketChannel{})

		encrypter := &mocks.IEncrypter{}
		encrypter.On("Decrypt", mock.Anything).Return([]byte("plain"), nil)
		encrypter.On("Encrypt", mock.Anything).Return(nil, errMock)
		dataChannel.encryption = encrypter

		err := dataChannel.handleEncryptionChallengeRequest(t.Context(), challengeMessage(t, []byte("from agent")))

		require.ErrorIs(t, err, errMock)
		require.ErrorContains(t, err, "encrypting challenge")
	})
}
