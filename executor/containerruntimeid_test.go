package executor

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	ecstypes "github.com/aws/aws-sdk-go-v2/service/ecs/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestContainerRuntimeID(t *testing.T) {
	t.Parallel()

	container := func(name, runtimeID *string) ecstypes.Container {
		return ecstypes.Container{Name: name, RuntimeId: runtimeID}
	}

	tasks := []ecstypes.Task{
		{Containers: []ecstypes.Container{
			container(nil, aws.String("no-name")),
			container(aws.String("pending"), nil),
			container(aws.String("sidecar"), aws.String("sidecar-id")),
		}},
		{Containers: []ecstypes.Container{
			container(aws.String("web"), aws.String("web-id")),
		}},
	}

	tests := []struct {
		name          string
		tasks         []ecstypes.Task
		containerName string
		want          string
		wantErr       error
	}{
		{name: "finds a container in a later task", tasks: tasks, containerName: "web", want: "web-id"},
		{name: "finds a container after skipped ones", tasks: tasks, containerName: "sidecar", want: "sidecar-id"},
		{name: "skips a container without a runtime ID", tasks: tasks, containerName: "pending", wantErr: ErrContainerNotFound},
		{name: "reports a missing container", tasks: tasks, containerName: "worker", wantErr: ErrContainerNotFound},
		{name: "reports no tasks", containerName: "web", wantErr: ErrTaskNotFound},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := containerRuntimeID(tc.tasks, tc.containerName)

			require.ErrorIs(t, err, tc.wantErr)
			assert.Equal(t, tc.want, got)
		})
	}
}
