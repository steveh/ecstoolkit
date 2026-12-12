package cluster

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws/arn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFirstTaskARN(t *testing.T) {
	t.Parallel()

	t.Run("parses the first ARN", func(t *testing.T) {
		t.Parallel()

		got, err := firstTaskARN([]string{
			"arn:aws:ecs:us-east-1:123456789012:task/cluster/first",
			"not an arn",
		})

		require.NoError(t, err)
		assert.Equal(t, arn.ARN{Partition: "aws", Service: "ecs", Region: "us-east-1", AccountID: "123456789012", Resource: "task/cluster/first"}, got)
	})

	t.Run("reports no tasks", func(t *testing.T) {
		t.Parallel()

		_, err := firstTaskARN(nil)

		require.ErrorIs(t, err, ErrNoTasks)
	})

	t.Run("reports an invalid ARN", func(t *testing.T) {
		t.Parallel()

		_, err := firstTaskARN([]string{"not an arn"})

		require.ErrorContains(t, err, "parsing task ARN")
	})
}
