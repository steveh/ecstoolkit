package datachannel

import (
	"errors"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	communicatorMocks "github.com/steveh/ecstoolkit/internal/communicator/mocks"
	"github.com/steveh/ecstoolkit/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

var errSendFailed = errors.New("send failed")

func TestResendOldestMessage(t *testing.T) {
	t.Parallel()

	const timeout = 200 * time.Millisecond

	sentAt := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	content := []byte("payload")

	tests := []struct {
		name        string
		buffered    bool
		attempt     int
		elapsed     time.Duration
		sendErr     error
		wantSends   int
		wantAttempt int
		wantSentAt  time.Time
		wantErr     error
	}{
		{name: "does nothing when no message is waiting", elapsed: time.Hour},
		{
			name: "waits until the timeout has passed", buffered: true, elapsed: timeout,
			wantAttempt: 0, wantSentAt: sentAt,
		},
		{
			name: "resends and records the attempt once the timeout has passed", buffered: true, elapsed: timeout + time.Nanosecond,
			wantSends: 1, wantAttempt: 1, wantSentAt: sentAt.Add(timeout + time.Nanosecond),
		},
		{
			name: "records the attempt when the send fails", buffered: true, elapsed: timeout + time.Nanosecond, sendErr: errSendFailed,
			wantSends: 1, wantAttempt: 1, wantSentAt: sentAt.Add(timeout + time.Nanosecond),
		},
		{
			name: "makes the last allowed resend", buffered: true, attempt: config.ResendMaxAttempt - 1, elapsed: time.Hour,
			wantSends: 1, wantAttempt: config.ResendMaxAttempt, wantSentAt: sentAt.Add(time.Hour),
		},
		{
			name: "times out after the maximum resends", buffered: true, attempt: config.ResendMaxAttempt, elapsed: time.Hour,
			wantAttempt: config.ResendMaxAttempt, wantSentAt: sentAt, wantErr: ErrTimedOut,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			mockWsChannel := &communicatorMocks.IWebSocketChannel{}
			mockWsChannel.On("SendMessage", content, websocket.BinaryMessage).Return(tc.sendErr).Maybe()

			dataChannel := getDataChannel(t, mockWsChannel)
			dataChannel.retransmissionTimeout = timeout

			if tc.buffered {
				dataChannel.outgoingMessageBuffer.ForcePushBack(StreamingMessage{
					Content: content, SequenceNumber: 7, LastSentTime: sentAt, ResendAttempt: tc.attempt,
				})
			}

			err := dataChannel.resendOldestMessage(sentAt.Add(tc.elapsed))

			require.ErrorIs(t, err, tc.wantErr)
			mockWsChannel.AssertNumberOfCalls(t, "SendMessage", tc.wantSends)

			front, ok := dataChannel.outgoingMessageBuffer.Front()
			require.Equal(t, tc.buffered, ok)

			if ok {
				assert.Equal(t, tc.wantAttempt, front.ResendAttempt)
				assert.Equal(t, tc.wantSentAt, front.LastSentTime)
			}
		})
	}
}

func TestResendOldestMessageSkipsAMessageAcknowledgedDuringTheResend(t *testing.T) {
	t.Parallel()

	content := []byte("payload")
	mockWsChannel := &communicatorMocks.IWebSocketChannel{}

	dataChannel := getDataChannel(t, mockWsChannel)
	dataChannel.outgoingMessageBuffer.ForcePushBack(StreamingMessage{Content: content, SequenceNumber: 7})

	// The ack arrives while the message is being resent.
	mockWsChannel.On("SendMessage", content, websocket.BinaryMessage).Run(func(_ mock.Arguments) {
		dataChannel.outgoingMessageBuffer.RemoveIf(func(m StreamingMessage) bool { return m.SequenceNumber == 7 })
	}).Return(nil)

	require.NoError(t, dataChannel.resendOldestMessage(time.Now()))

	_, ok := dataChannel.outgoingMessageBuffer.Front()
	assert.False(t, ok, "an acknowledged message must not be written back")
}
