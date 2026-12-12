package executor

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBuildTargetID(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		taskARN string
		want    string
		wantMsg string
	}{
		{
			name:    "joins the cluster, task ID and runtime ID",
			taskARN: "arn:aws:ecs:us-east-1:123456789012:task/my-cluster/0123456789abcdef",
			want:    "ecs:my-cluster_0123456789abcdef_runtime-1",
		},
		{
			name:    "rejects a task ARN in the old short format",
			taskARN: "arn:aws:ecs:us-east-1:123456789012:task/0123456789abcdef",
			wantMsg: "invalid resource ID",
		},
		{
			name:    "rejects a value that is not an ARN",
			taskARN: "0123456789abcdef",
			wantMsg: "invalid ARN",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := buildTargetID("my-cluster", tc.taskARN, "runtime-1")

			if tc.wantMsg == "" {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, ErrInvalidARN)
				require.ErrorContains(t, err, tc.wantMsg)
			}

			assert.Equal(t, tc.want, got)
		})
	}
}
