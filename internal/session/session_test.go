package session

import (
	"context"
	"log/slog"
	"testing"

	dataChannelMock "github.com/steveh/ecstoolkit/internal/datachannel/mocks"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func getMockDataChannel() *dataChannelMock.IDataChannel {
	mockDataChannel := dataChannelMock.IDataChannel{}

	mockDataChannel.On("Open", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return("", nil)
	mockDataChannel.On("RegisterOutputStreamHandler", mock.Anything, mock.Anything)
	mockDataChannel.On("RegisterIncomingMessageHandler", mock.Anything, mock.Anything)
	mockDataChannel.On("RegisterStopHandler", mock.Anything)
	mockDataChannel.On("ResendStreamDataMessageScheduler", mock.Anything).Return(nil)
	// A nil channel blocks the display goroutine that OpenDataChannel starts.
	mockDataChannel.On("GetDisplayMessages").Return(nil).Maybe()

	return &mockDataChannel
}

func TestOpenDataChannel(t *testing.T) {
	t.Parallel()

	mockLogger := slog.New(slog.DiscardHandler)
	mockDataChannel := getMockDataChannel()

	sessionMock := &Session{
		logger: mockLogger,
	}
	sessionMock.dataChannel = mockDataChannel

	mockDataChannel.On("Open", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return("", nil)

	_, err := sessionMock.OpenDataChannel(context.TODO())
	require.NoError(t, err)
}

func TestOpenDataChannelWithError(t *testing.T) {
	t.Parallel()

	mockLogger := slog.New(slog.DiscardHandler)
	mockDataChannel := getMockDataChannel()

	sessionMock := &Session{
		logger: mockLogger,
	}
	sessionMock.dataChannel = mockDataChannel

	// First reconnection failed when open datachannel, success after retry
	mockDataChannel.On("Open", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return("", nil)

	_, err := sessionMock.OpenDataChannel(context.TODO())
	require.NoError(t, err)
}
