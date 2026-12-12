package cluster

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	autoscalingtypes "github.com/aws/aws-sdk-go-v2/service/applicationautoscaling/types"
	"github.com/stretchr/testify/assert"
)

func TestSuspendedState(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		options   AutoscalingOptions
		wantState autoscalingtypes.SuspendedState
		wantArgs  []any
	}{
		{
			name: "leaves unset options unchanged",
		},
		{
			name:    "suspends each kind of scaling that is disabled",
			options: AutoscalingOptions{ScaleIn: aws.Bool(false), ScaleOut: aws.Bool(false), ScheduledScaling: aws.Bool(false)},
			wantState: autoscalingtypes.SuspendedState{
				DynamicScalingInSuspended:  aws.Bool(true),
				DynamicScalingOutSuspended: aws.Bool(true),
				ScheduledScalingSuspended:  aws.Bool(true),
			},
			wantArgs: []any{"scale_in", false, "scale_out", false, "scheduled", false},
		},
		{
			name:      "resumes scale in only",
			options:   AutoscalingOptions{ScaleIn: aws.Bool(true)},
			wantState: autoscalingtypes.SuspendedState{DynamicScalingInSuspended: aws.Bool(false)},
			wantArgs:  []any{"scale_in", true},
		},
		{
			name:      "resumes scale out only",
			options:   AutoscalingOptions{ScaleOut: aws.Bool(true)},
			wantState: autoscalingtypes.SuspendedState{DynamicScalingOutSuspended: aws.Bool(false)},
			wantArgs:  []any{"scale_out", true},
		},
		{
			name:      "resumes scheduled scaling only",
			options:   AutoscalingOptions{ScheduledScaling: aws.Bool(true)},
			wantState: autoscalingtypes.SuspendedState{ScheduledScalingSuspended: aws.Bool(false)},
			wantArgs:  []any{"scheduled", true},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			state, args := suspendedState(&tc.options)

			assert.Equal(t, tc.wantState, state)
			assert.Equal(t, tc.wantArgs, args)
		})
	}
}
