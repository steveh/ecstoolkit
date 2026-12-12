package cluster

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	ecstypes "github.com/aws/aws-sdk-go-v2/service/ecs/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFirstService(t *testing.T) {
	t.Parallel()

	t.Run("returns the first service", func(t *testing.T) {
		t.Parallel()

		got, err := firstService([]ecstypes.Service{
			{ServiceName: aws.String("web")},
			{ServiceName: aws.String("worker")},
		})

		require.NoError(t, err)
		assert.Equal(t, "web", *got.ServiceName)
	})

	t.Run("reports no services", func(t *testing.T) {
		t.Parallel()

		got, err := firstService(nil)

		require.ErrorIs(t, err, ErrServiceNotFound)
		assert.Nil(t, got)
	})
}
