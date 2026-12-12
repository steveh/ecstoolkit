package executor

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"testing"

	"github.com/steveh/ecstoolkit/internal/config"
	"github.com/steveh/ecstoolkit/internal/datachannel/mocks"
	"github.com/steveh/ecstoolkit/internal/session"
	"github.com/steveh/ecstoolkit/internal/session/sessionutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

var errHandlers = errors.New("handlers failed")

func TestNewSessionPlugin(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		sessionType string
		wantName    string
		wantErr     error
	}{
		{name: "creates a shell session", sessionType: config.ShellPluginName, wantName: config.ShellPluginName},
		{name: "creates a port session", sessionType: config.PortPluginName, wantName: config.PortPluginName},
		{name: "rejects an unknown session type", sessionType: "InteractiveCommands", wantErr: ErrInvalidSessionType},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			logger := slog.New(slog.DiscardHandler)

			dataChannel := mocks.NewIDataChannel(t)
			dataChannel.EXPECT().GetSessionProperties().Return(map[string]any{"type": "LocalPortForwarding"}).Maybe()
			dataChannel.EXPECT().GetAgentVersion().Return("3.1.0.0").Maybe()
			dataChannel.EXPECT().GetTargetID().Return("ecs:cluster_task_runtime").Maybe()
			dataChannel.EXPECT().RegisterOutputStreamHandler(mock.Anything, true).Maybe()
			dataChannel.EXPECT().RegisterStopHandler(mock.Anything).Maybe()
			dataChannel.EXPECT().RegisterIncomingMessageHandler(mock.Anything).Maybe()

			sess, err := session.NewSession(nil, dataChannel, "session-1", logger, io.Discard)
			require.NoError(t, err)

			plugin, err := newSessionPlugin(logger, sess, tc.sessionType, sessionutil.IO{Stdin: &bytes.Buffer{}, Stdout: io.Discard})

			require.ErrorIs(t, err, tc.wantErr)

			if tc.wantErr == nil {
				assert.Equal(t, tc.wantName, plugin.Name())
			}
		})
	}
}

func TestHandlersError(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		err     error
		wantErr error
	}{
		{name: "returns nil when the handlers end cleanly"},
		{name: "ignores a closed connection", err: fmt.Errorf("reading: %w", net.ErrClosed)},
		{name: "returns any other error", err: errHandlers, wantErr: errHandlers},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			err := handlersError(tc.err)

			if tc.wantErr == nil {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, tc.wantErr)
			}
		})
	}
}
