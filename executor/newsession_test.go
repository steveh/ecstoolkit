package executor

import (
	"io"
	"log/slog"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewSessionWiresTheIDsIntoTheSession(t *testing.T) {
	t.Parallel()

	e := &Executor{logger: slog.New(slog.DiscardHandler)}

	sess, err := e.newSession("ecs:cluster_task_runtime", aws.String("session-1"), aws.String("wss://example.invalid/stream"), aws.String("token"), io.Discard)

	require.NoError(t, err)
	assert.Equal(t, "session-1", sess.GetSessionID())
	assert.Equal(t, "ecs:cluster_task_runtime", sess.GetTargetID())
}

func TestNewSessionRejectsAnIncompleteResponse(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		sessionID *string
		streamURL *string
	}{
		{name: "without a session ID", streamURL: aws.String("wss://example.invalid/stream")},
		{name: "without a stream URL", sessionID: aws.String("session-1")},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			e := &Executor{logger: slog.New(slog.DiscardHandler)}

			_, err := e.newSession("ecs:cluster_task_runtime", tc.sessionID, tc.streamURL, aws.String("token"), io.Discard)

			require.ErrorIs(t, err, ErrIncompleteSession)
		})
	}
}

func TestNewSessionAcceptsAMissingToken(t *testing.T) {
	t.Parallel()

	e := &Executor{logger: slog.New(slog.DiscardHandler)}

	_, err := e.newSession("ecs:cluster_task_runtime", aws.String("session-1"), aws.String("wss://example.invalid/stream"), nil, io.Discard)

	require.NoError(t, err)
}
