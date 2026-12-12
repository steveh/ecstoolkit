package cluster

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	ecstypes "github.com/aws/aws-sdk-go-v2/service/ecs/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReplaceImageTags(t *testing.T) {
	t.Parallel()

	t.Run("replaces the tag of each container", func(t *testing.T) {
		t.Parallel()

		containers := []ecstypes.ContainerDefinition{
			{Image: aws.String("123.dkr.ecr.us-east-1.amazonaws.com/web:v1")},
			{Image: aws.String("public.ecr.aws/sidecar:latest")},
		}

		err := replaceImageTags(containers, func(repo, image, tag string) string {
			return image + "-" + tag + "-next"
		})

		require.NoError(t, err)
		assert.Equal(t, "123.dkr.ecr.us-east-1.amazonaws.com/web:web-v1-next", *containers[0].Image)
		assert.Equal(t, "public.ecr.aws/sidecar:sidecar-latest-next", *containers[1].Image)
	})

	t.Run("reports an image without a tag", func(t *testing.T) {
		t.Parallel()

		containers := []ecstypes.ContainerDefinition{{Image: aws.String("public.ecr.aws/sidecar")}}

		err := replaceImageTags(containers, func(_, _, tag string) string { return tag })

		require.ErrorIs(t, err, ErrInvalidImage)
		require.ErrorContains(t, err, "split image")
	})
}
