package session

import (
	"errors"
	"testing"

	dataChannelMock "github.com/steveh/ecstoolkit/internal/datachannel/mocks"
	"github.com/steveh/ecstoolkit/internal/message"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

var errSendFailed = errors.New("send failed")

func TestSessionSendFlag(t *testing.T) {
	t.Parallel()

	t.Run("sends the flag through the data channel", func(t *testing.T) {
		t.Parallel()

		dataChannel := &dataChannelMock.IDataChannel{}
		dataChannel.On("SendFlag", mock.Anything, message.TerminateSession).Return(nil).Once()

		require.NoError(t, (&Session{dataChannel: dataChannel}).SendFlag(t.Context(), message.TerminateSession))
		dataChannel.AssertExpectations(t)
	})

	t.Run("returns a failure to send the flag", func(t *testing.T) {
		t.Parallel()

		dataChannel := &dataChannelMock.IDataChannel{}
		dataChannel.On("SendFlag", mock.Anything, message.TerminateSession).Return(errSendFailed)

		require.ErrorIs(t, (&Session{dataChannel: dataChannel}).SendFlag(t.Context(), message.TerminateSession), errSendFailed)
	})
}
