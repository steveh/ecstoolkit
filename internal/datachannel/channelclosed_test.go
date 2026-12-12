package datachannel

import (
	"testing"

	communicatorMocks "github.com/steveh/ecstoolkit/internal/communicator/mocks"
	"github.com/steveh/ecstoolkit/internal/message"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHandleChannelClosedMessage(t *testing.T) {
	t.Parallel()

	closed := getClientMessage(0, message.ChannelClosedMessage, uint32(message.Output), []byte(`{"Output":"session ended"}`))

	t.Run("calls the stop handler", func(t *testing.T) {
		t.Parallel()

		dataChannel := getDataChannel(t, &communicatorMocks.IWebSocketChannel{})

		stops := 0

		dataChannel.RegisterStopHandler(func() error {
			stops++

			return nil
		})

		require.NoError(t, dataChannel.handleChannelClosedMessage(closed))
		assert.Equal(t, 1, stops)
	})

	t.Run("reports a stop handler failure", func(t *testing.T) {
		t.Parallel()

		dataChannel := getDataChannel(t, &communicatorMocks.IWebSocketChannel{})
		dataChannel.RegisterStopHandler(func() error { return errMock })

		err := dataChannel.handleChannelClosedMessage(closed)

		require.ErrorIs(t, err, errMock)
		require.ErrorContains(t, err, "calling stop handler")
	})

	t.Run("reports a message that is not a channel closed message", func(t *testing.T) {
		t.Parallel()

		dataChannel := getDataChannel(t, &communicatorMocks.IWebSocketChannel{})

		stops := 0

		dataChannel.RegisterStopHandler(func() error {
			stops++

			return nil
		})

		msg := getClientMessage(0, message.OutputStreamMessage, uint32(message.Output), []byte(`{}`))

		require.ErrorContains(t, dataChannel.handleChannelClosedMessage(msg), "deserializing channel closed message")
		assert.Zero(t, stops)
	})
}
