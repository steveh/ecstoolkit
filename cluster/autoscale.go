package cluster

import (
	"context"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/applicationautoscaling"
	autoscalingtypes "github.com/aws/aws-sdk-go-v2/service/applicationautoscaling/types"
)

// AutoscalingOptions contains options for autoscaling a service.
type AutoscalingOptions struct {
	ScaleIn          *bool
	ScaleOut         *bool
	ScheduledScaling *bool
}

// Autoscale autoscales a service by registering a scalable target with the specified options.
//
//nomutant:all wiring only; the suspended state is built in suspendedState.
func (c *Cluster) Autoscale(ctx context.Context, serviceName string, options *AutoscalingOptions) error {
	resourceID := fmt.Sprintf("service/%s/%s", c.clusterName, serviceName)

	state, args := suspendedState(options)
	args = append([]any{"service", serviceName}, args...)

	c.logger.Debug("Registering scalable target", args...)

	if _, err := c.autoscalingClient.RegisterScalableTarget(ctx, &applicationautoscaling.RegisterScalableTargetInput{
		ServiceNamespace:  autoscalingtypes.ServiceNamespaceEcs,
		ScalableDimension: autoscalingtypes.ScalableDimensionECSServiceDesiredCount,
		ResourceId:        &resourceID,
		SuspendedState:    &state,
	}); err != nil {
		return fmt.Errorf("updating autoscaling: %w", err)
	}

	return nil
}

// suspendedState returns the suspended state for the options that are set, and the same choices as log arguments.
// Enabling a kind of scaling means it is not suspended.
func suspendedState(options *AutoscalingOptions) (autoscalingtypes.SuspendedState, []any) {
	state := autoscalingtypes.SuspendedState{}

	var args []any

	if options.ScaleIn != nil {
		state.DynamicScalingInSuspended = aws.Bool(!*options.ScaleIn)
		args = append(args, "scale_in", *options.ScaleIn)
	}

	if options.ScaleOut != nil {
		state.DynamicScalingOutSuspended = aws.Bool(!*options.ScaleOut)
		args = append(args, "scale_out", *options.ScaleOut)
	}

	if options.ScheduledScaling != nil {
		state.ScheduledScalingSuspended = aws.Bool(!*options.ScheduledScaling)
		args = append(args, "scheduled", *options.ScheduledScaling)
	}

	return state, args
}
