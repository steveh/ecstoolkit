package cluster

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	autoscalingtypes "github.com/aws/aws-sdk-go-v2/service/applicationautoscaling/types"
	"github.com/aws/aws-sdk-go-v2/service/ecs"
	ecstypes "github.com/aws/aws-sdk-go-v2/service/ecs/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFirstRunTask(t *testing.T) {
	t.Parallel()

	tasks := []ecstypes.Task{{TaskArn: aws.String("first")}, {TaskArn: aws.String("second")}}

	t.Run("returns the first task", func(t *testing.T) {
		t.Parallel()

		got, err := firstRunTask(&ecs.RunTaskOutput{Tasks: tasks})

		require.NoError(t, err)
		assert.Equal(t, "first", aws.ToString(got.TaskArn))
	})

	t.Run("reports the first failure", func(t *testing.T) {
		t.Parallel()

		_, err := firstRunTask(&ecs.RunTaskOutput{
			Tasks:    tasks,
			Failures: []ecstypes.Failure{{Reason: aws.String("RESOURCE:MEMORY"), Detail: aws.String("no capacity")}},
		})

		require.ErrorIs(t, err, ErrRunTaskFailed)
		require.ErrorContains(t, err, "RESOURCE:MEMORY no capacity")
	})

	t.Run("reports no task started", func(t *testing.T) {
		t.Parallel()

		_, err := firstRunTask(&ecs.RunTaskOutput{})

		require.ErrorIs(t, err, ErrRunTaskFailed)
	})
}

func TestFirstTask(t *testing.T) {
	t.Parallel()

	got, err := firstTask([]ecstypes.Task{{TaskArn: aws.String("first")}, {TaskArn: aws.String("second")}})
	require.NoError(t, err)
	assert.Equal(t, "first", aws.ToString(got.TaskArn))

	_, err = firstTask(nil)
	require.ErrorIs(t, err, ErrTaskNotFound)
}

func TestFirstScalableTarget(t *testing.T) {
	t.Parallel()

	got := firstScalableTarget([]autoscalingtypes.ScalableTarget{{MinCapacity: aws.Int32(1)}, {MinCapacity: aws.Int32(2)}})
	require.NotNil(t, got)
	assert.Equal(t, int32(1), aws.ToInt32(got.MinCapacity))

	assert.Nil(t, firstScalableTarget(nil))
}
