package session

import (
	"testing"

	dataChannelMock "github.com/steveh/ecstoolkit/internal/datachannel/mocks"
	"github.com/steveh/ecstoolkit/internal/message"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestSessionSendInputDataMessage(t *testing.T) {
	t.Parallel()

	t.Run("sends the input through the data channel", func(t *testing.T) {
		t.Parallel()

		dataChannel := &dataChannelMock.IDataChannel{}
		dataChannel.On("SendInputDataMessage", mock.Anything, message.Output, []byte("ls")).Return(nil).Once()

		require.NoError(t, (&Session{dataChannel: dataChannel}).SendInputDataMessage(t.Context(), message.Output, []byte("ls")))
		dataChannel.AssertExpectations(t)
	})

	t.Run("returns a failure to send the input", func(t *testing.T) {
		t.Parallel()

		dataChannel := &dataChannelMock.IDataChannel{}
		dataChannel.On("SendInputDataMessage", mock.Anything, message.Output, []byte("ls")).Return(errSendFailed)

		err := (&Session{dataChannel: dataChannel}).SendInputDataMessage(t.Context(), message.Output, []byte("ls"))

		require.ErrorIs(t, err, errSendFailed)
	})
}
