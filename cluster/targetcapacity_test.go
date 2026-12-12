package cluster

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	autoscalingtypes "github.com/aws/aws-sdk-go-v2/service/applicationautoscaling/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTargetCapacity(t *testing.T) {
	t.Parallel()

	both := autoscalingtypes.ScalableTarget{MinCapacity: aws.Int32(2), MaxCapacity: aws.Int32(8)}

	tests := []struct {
		name    string
		target  autoscalingtypes.ScalableTarget
		isMin   bool
		isMax   bool
		want    int32
		wantMsg string
	}{
		{name: "returns the min capacity", target: both, isMin: true, want: 2},
		{name: "returns the max capacity", target: both, isMax: true, want: 8},
		{name: "prefers min when both are chosen", target: both, isMin: true, isMax: true, want: 2},
		{name: "returns zero when neither is chosen", target: both},
		{name: "reports an undefined min capacity", target: autoscalingtypes.ScalableTarget{MaxCapacity: aws.Int32(8)}, isMin: true, wantMsg: "min capacity is undefined"},
		{name: "reports an undefined max capacity", target: autoscalingtypes.ScalableTarget{MinCapacity: aws.Int32(2)}, isMax: true, wantMsg: "max capacity is undefined"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := targetCapacity(tc.target, "web", tc.isMin, tc.isMax)

			if tc.wantMsg == "" {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, ErrInvalidOption)
				require.ErrorContains(t, err, tc.wantMsg)
			}

			assert.Equal(t, tc.want, got)
		})
	}
}
