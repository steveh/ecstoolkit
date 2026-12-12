package datachannel

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	communicatorMocks "github.com/steveh/ecstoolkit/internal/communicator/mocks"
	"github.com/steveh/ecstoolkit/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

var (
	errOpenFailed     = errors.New("open failed")
	errTimeoutHandled = errors.New("timeout handled")
)

func TestOpenRetriesAndReportsResendTimeouts(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		openErrs   []error
		wantOpens  int
		wantCloses int
	}{
		{name: "opens once when the first attempt succeeds", openErrs: []error{nil}, wantOpens: 1},
		{name: "reconnects when the first attempt fails", openErrs: []error{errOpenFailed, nil}, wantOpens: 2, wantCloses: 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ws := &communicatorMocks.IWebSocketChannel{}
			for _, err := range tc.openErrs {
				ws.On("Open").Return(err).Once()
			}

			ws.On("Close").Return(nil)
			ws.On("GetChannelToken").Return("token")
			ws.On("GetStreamURL").Return("wss://example.invalid")
			ws.On("SendMessage", mock.Anything, mock.Anything).Return(nil)
			ws.On("ReadMessage").Return(nil, io.EOF)

			dataChannel := getDataChannel(t, ws)

			// A message out of resends makes the resend scheduler time out on its first tick.
			dataChannel.outgoingMessageBuffer.ForcePushBack(StreamingMessage{ResendAttempt: config.ResendMaxAttempt})

			timeouts := make(chan struct{}, 1)
			timeoutHandler := func(context.Context) error {
				timeouts <- struct{}{}

				return errTimeoutHandled
			}

			done := make(chan error, 1)

			go func() {
				_, err := dataChannel.Open(context.Background(), func(context.Context) (string, string, error) { return "", "", nil }, timeoutHandler)
				done <- err
			}()

			select {
			case err := <-done:
				require.ErrorIs(t, err, errTimeoutHandled)
			case <-time.After(5 * time.Second):
				t.Fatal("Open did not return after the resend timeout")
			}

			assert.Len(t, timeouts, 1, "the timeout handler runs once")
			ws.AssertNumberOfCalls(t, "Open", tc.wantOpens)
			ws.AssertNumberOfCalls(t, "Close", tc.wantCloses)
		})
	}
}
