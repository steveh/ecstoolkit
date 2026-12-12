package executor

import (
	"testing"

	"github.com/steveh/ecstoolkit/log"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewSessionWiresTheIDsIntoTheSession(t *testing.T) {
	t.Parallel()

	e := &Executor{logger: log.NewMockLog()}

	sess, err := e.newSession("ecs:cluster_task_runtime", "session-1", "wss://example.invalid/stream", "token")

	require.NoError(t, err)
	assert.Equal(t, "session-1", sess.GetSessionID())
	assert.Equal(t, "ecs:cluster_task_runtime", sess.GetTargetID())
}
