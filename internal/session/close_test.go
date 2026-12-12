package session

import (
	"errors"
	"testing"

	dataChannelMock "github.com/steveh/ecstoolkit/internal/datachannel/mocks"
	"github.com/stretchr/testify/require"
)

var errCloseFailed = errors.New("close failed")

func TestSessionClose(t *testing.T) {
	t.Parallel()

	t.Run("closes the data channel", func(t *testing.T) {
		t.Parallel()

		dataChannel := &dataChannelMock.IDataChannel{}
		dataChannel.On("Close").Return(nil).Once()

		require.NoError(t, (&Session{dataChannel: dataChannel}).Close())
		dataChannel.AssertExpectations(t)
	})

	t.Run("returns a failure to close the data channel", func(t *testing.T) {
		t.Parallel()

		dataChannel := &dataChannelMock.IDataChannel{}
		dataChannel.On("Close").Return(errCloseFailed)

		require.ErrorIs(t, (&Session{dataChannel: dataChannel}).Close(), errCloseFailed)
	})
}
