package cluster

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	ecstypes "github.com/aws/aws-sdk-go-v2/service/ecs/types"
	"github.com/stretchr/testify/assert"
)

func TestReplaceImageTags(t *testing.T) {
	t.Parallel()

	type call struct{ repo, image, tag string }

	tests := []struct {
		name        string
		image       string
		replacement string
		wantCall    *call
		wantImage   string
	}{
		{name: "replaces an ECR image tag", image: "123.dkr.ecr.us-west-2.amazonaws.com/app:abc", replacement: "def", wantCall: &call{"123.dkr.ecr.us-west-2.amazonaws.com", "app", "abc"}, wantImage: "123.dkr.ecr.us-west-2.amazonaws.com/app:def"},
		{name: "keeps a registry port out of the tag", image: "host:5000/team/app:abc", replacement: "def", wantCall: &call{"host:5000", "team/app", "abc"}, wantImage: "host:5000/team/app:def"},
		{name: "replaces the tag of an image with no repository", image: "nginx:latest", replacement: "1.27", wantCall: &call{"", "nginx", "latest"}, wantImage: "nginx:1.27"},
		{name: "appends a tag to an untagged image", image: "nginx", replacement: "1.27", wantCall: &call{"", "nginx", ""}, wantImage: "nginx:1.27"},
		{name: "leaves an image alone when the replacer returns its tag", image: "nginx:latest", replacement: "latest", wantCall: &call{"", "nginx", "latest"}, wantImage: "nginx:latest"},
		{name: "leaves an image alone when the replacer returns nothing", image: "nginx", replacement: "", wantCall: &call{"", "nginx", ""}, wantImage: "nginx"},
		{name: "does not touch an image pinned by digest", image: "nginx@sha256:0123abcd", replacement: "1.27", wantImage: "nginx@sha256:0123abcd"},
		{name: "does not touch a tagged image pinned by digest", image: "host:5000/app:abc@sha256:0123abcd", replacement: "def", wantImage: "host:5000/app:abc@sha256:0123abcd"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			containers := []ecstypes.ContainerDefinition{{Image: aws.String(tc.image)}}

			var got *call

			replaceImageTags(containers, func(repo, image, tag string) string {
				got = &call{repo, image, tag}

				return tc.replacement
			})

			assert.Equal(t, tc.wantCall, got)
			assert.Equal(t, tc.wantImage, *containers[0].Image)
		})
	}

	t.Run("skips a container without an image", func(t *testing.T) {
		t.Parallel()

		containers := []ecstypes.ContainerDefinition{{}}

		replaceImageTags(containers, func(_, _, _ string) string {
			t.Error("replacer called for a container without an image")

			return "x"
		})

		assert.Nil(t, containers[0].Image)
	})
}
