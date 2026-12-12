package executor

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	ecstypes "github.com/aws/aws-sdk-go-v2/service/ecs/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAgentReady(t *testing.T) {
	t.Parallel()

	const web = "web"

	task := func(status, container string, agents ...ecstypes.ManagedAgent) ecstypes.Task {
		return ecstypes.Task{
			LastStatus: aws.String(status),
			Containers: []ecstypes.Container{{Name: aws.String(container), ManagedAgents: agents}},
		}
	}
	execAgent := func(status string) ecstypes.ManagedAgent {
		return ecstypes.ManagedAgent{Name: ecstypes.ManagedAgentNameExecuteCommandAgent, LastStatus: aws.String(status)}
	}

	tests := []struct {
		name      string
		tasks     []ecstypes.Task
		wantReady bool
		wantErr   error
	}{
		{name: "no tasks yet", tasks: nil},
		{name: "task stopped", tasks: []ecstypes.Task{task("STOPPED", web, execAgent("RUNNING"))}, wantErr: ErrAgentTaskStopped},
		{name: "agent running", tasks: []ecstypes.Task{task("RUNNING", web, execAgent("RUNNING"))}, wantReady: true},
		{name: "agent pending", tasks: []ecstypes.Task{task("RUNNING", web, execAgent("PENDING"))}},
		{name: "agent running in another container", tasks: []ecstypes.Task{task("RUNNING", "sidecar", execAgent("RUNNING"))}},
		{name: "other agent running", tasks: []ecstypes.Task{task("RUNNING", web, ecstypes.ManagedAgent{Name: "OtherAgent", LastStatus: aws.String("RUNNING")})}},
		{
			name: "agent running in a later container",
			tasks: []ecstypes.Task{{
				LastStatus: aws.String("RUNNING"),
				Containers: []ecstypes.Container{
					{Name: aws.String("sidecar")},
					{Name: aws.String(web), ManagedAgents: []ecstypes.ManagedAgent{execAgent("RUNNING")}},
				},
			}},
			wantReady: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ready, err := agentReady(tc.tasks, web)

			require.ErrorIs(t, err, tc.wantErr)
			assert.Equal(t, tc.wantReady, ready)
		})
	}
}
