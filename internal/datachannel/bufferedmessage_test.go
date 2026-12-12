package datachannel

import (
	"context"
	"errors"
	"testing"

	communicatorMocks "github.com/steveh/ecstoolkit/internal/communicator/mocks"
	"github.com/steveh/ecstoolkit/internal/encryption/mocks"
	"github.com/steveh/ecstoolkit/internal/message"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var errDecryptFailed = errors.New("decrypt failed")

func TestProcessBufferedMessageDecryptsOutput(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		encrypted   bool
		payloadType message.PayloadType
		decryptErr  error
		wantPayload string
		wantErr     error
	}{
		{name: "decrypts output", encrypted: true, payloadType: message.Output, wantPayload: "plain"},
		{name: "decrypts standard error", encrypted: true, payloadType: message.StdErr, wantPayload: "plain"},
		{name: "decrypts exit codes", encrypted: true, payloadType: message.ExitCode, wantPayload: "plain"},
		{name: "leaves other payload types alone", encrypted: true, payloadType: message.HandshakeCompletePayloadType, wantPayload: "cipher"},
		{name: "leaves output alone without encryption", payloadType: message.Output, wantPayload: "cipher"},
		{name: "stops when decryption fails", encrypted: true, payloadType: message.Output, decryptErr: errDecryptFailed, wantErr: errDecryptFailed},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			dataChannel := getDataChannel(t, &communicatorMocks.IWebSocketChannel{})

			encrypter := &mocks.IEncrypter{}
			encrypter.On("Decrypt", []byte("cipher")).Return([]byte("plain"), tc.decryptErr).Maybe()

			dataChannel.encryptionEnabled = tc.encrypted
			dataChannel.encryption = encrypter

			var handled []string

			dataChannel.RegisterOutputStreamHandler(func(_ context.Context, m message.ClientMessage) (bool, error) {
				handled = append(handled, string(m.Payload))

				return true, nil
			}, true)

			clientMessage := getClientMessage(0, message.OutputStreamMessage, uint32(tc.payloadType), []byte("cipher"))

			content, err := clientMessage.SerializeClientMessage()
			require.NoError(t, err)

			err = dataChannel.processBufferedMessage(t.Context(), message.ClientMessage{}, StreamingMessage{Content: content})

			require.ErrorIs(t, err, tc.wantErr)

			if tc.wantErr != nil {
				assert.Empty(t, handled)
				assert.Equal(t, int64(0), dataChannel.expectedSequenceNumber.Load())

				return
			}

			assert.Equal(t, []string{tc.wantPayload}, handled)
			assert.Equal(t, int64(1), dataChannel.expectedSequenceNumber.Load())
		})
	}
}
