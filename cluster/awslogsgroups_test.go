package cluster

import (
	"testing"

	ecstypes "github.com/aws/aws-sdk-go-v2/service/ecs/types"
	"github.com/stretchr/testify/assert"
)

func TestAddAwslogsGroups(t *testing.T) {
	t.Parallel()

	awslogs := func(options map[string]string) ecstypes.ContainerDefinition {
		return ecstypes.ContainerDefinition{LogConfiguration: &ecstypes.LogConfiguration{
			LogDriver: ecstypes.LogDriverAwslogs,
			Options:   options,
		}}
	}

	names := map[string]struct{}{"existing": {}}

	addAwslogsGroups(names, []ecstypes.ContainerDefinition{
		awslogs(map[string]string{"awslogs-group": "web", "awslogs-region": "us-east-1"}),
		awslogs(map[string]string{"awslogs-group": "web"}),
		awslogs(map[string]string{"awslogs-stream-prefix": "worker"}),
		{},
		{LogConfiguration: &ecstypes.LogConfiguration{
			LogDriver: ecstypes.LogDriverFluentd,
			Options:   map[string]string{"awslogs-group": "fluentd"},
		}},
	})

	assert.Equal(t, map[string]struct{}{"existing": {}, "web": {}}, names)
}
