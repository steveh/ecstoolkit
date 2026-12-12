package datachannel

import (
	"context"
	"errors"
	"testing"

	communicatorMocks "github.com/steveh/ecstoolkit/internal/communicator/mocks"
	"github.com/steveh/ecstoolkit/internal/message"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var errHandlerFailed = errors.New("handler failed")

type handlerResult struct {
	ready bool
	err   error
}

func TestProcessOutputMessageWithHandlersChain(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		sessionType string
		specific    bool
		results     []handlerResult
		wantReady   bool
		wantErr     error
		wantCalls   int
	}{
		{
			name:        "waits while a known session type has no specific handler",
			sessionType: "Port",
			results:     []handlerResult{{ready: true}},
			wantCalls:   0,
		},
		{
			name:      "runs the handlers before the session type is known",
			results:   []handlerResult{{ready: true}},
			wantReady: true,
			wantCalls: 1,
		},
		{
			name:        "runs every handler while each is ready",
			sessionType: "Port",
			specific:    true,
			results:     []handlerResult{{ready: true}, {ready: true}},
			wantReady:   true,
			wantCalls:   2,
		},
		{
			name:        "stops at a handler that is not ready",
			sessionType: "Port",
			specific:    true,
			results:     []handlerResult{{ready: false}, {ready: true}},
			wantCalls:   1,
		},
		{
			name:        "stops at a handler that fails",
			sessionType: "Port",
			specific:    true,
			results:     []handlerResult{{ready: true, err: errHandlerFailed}, {ready: true}},
			wantReady:   true,
			wantErr:     errHandlerFailed,
			wantCalls:   1,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			dataChannel := getDataChannel(t, &communicatorMocks.IWebSocketChannel{})
			dataChannel.sessionType = tc.sessionType

			calls := 0

			for _, r := range tc.results {
				dataChannel.RegisterOutputStreamHandler(func(context.Context, message.ClientMessage) (bool, error) {
					calls++

					return r.ready, r.err
				}, tc.specific)
			}

			ready, err := dataChannel.processOutputMessageWithHandlers(t.Context(), message.ClientMessage{})

			require.ErrorIs(t, err, tc.wantErr)
			assert.Equal(t, tc.wantReady, ready, "ready")
			assert.Equal(t, tc.wantCalls, calls, "handlers called")
		})
	}
}
