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
	state, args := suspendedState(options)
	args = append([]any{"service", serviceName}, args...)

	c.logger.Debug("Registering scalable target", args...)

	if _, err := c.autoscalingClient.RegisterScalableTarget(ctx, &applicationautoscaling.RegisterScalableTargetInput{
		ServiceNamespace:  autoscalingtypes.ServiceNamespaceEcs,
		ScalableDimension: autoscalingtypes.ScalableDimensionECSServiceDesiredCount,
		ResourceId:        aws.String(c.scalingResourceID(serviceName)),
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

// DescribeScalableTarget returns the scalable target registered for a service's desired count, or nil when there is none.
//
//nomutant:all wiring only; the target choice is in firstScalableTarget.
func (c *Cluster) DescribeScalableTarget(ctx context.Context, serviceName string) (*autoscalingtypes.ScalableTarget, error) {
	c.logger.Debug("Describing scalable target", "service", serviceName)

	res, err := c.autoscalingClient.DescribeScalableTargets(ctx, &applicationautoscaling.DescribeScalableTargetsInput{
		ServiceNamespace:  autoscalingtypes.ServiceNamespaceEcs,
		ScalableDimension: autoscalingtypes.ScalableDimensionECSServiceDesiredCount,
		ResourceIds:       []string{c.scalingResourceID(serviceName)},
	})
	if err != nil {
		return nil, fmt.Errorf("describing scalable targets: %w", err)
	}

	return firstScalableTarget(res.ScalableTargets), nil
}

// firstScalableTarget returns the first of the targets, or nil when there are none.
func firstScalableTarget(targets []autoscalingtypes.ScalableTarget) *autoscalingtypes.ScalableTarget {
	if len(targets) == 0 {
		return nil
	}

	return &targets[0]
}

// DescribeScalingPolicies returns every scaling policy for a service's desired count.
//
//nomutant:all wiring only; the loop only pages and returns the call's error.
func (c *Cluster) DescribeScalingPolicies(ctx context.Context, serviceName string) ([]autoscalingtypes.ScalingPolicy, error) {
	p := applicationautoscaling.NewDescribeScalingPoliciesPaginator(c.autoscalingClient, &applicationautoscaling.DescribeScalingPoliciesInput{
		ServiceNamespace:  autoscalingtypes.ServiceNamespaceEcs,
		ScalableDimension: autoscalingtypes.ScalableDimensionECSServiceDesiredCount,
		ResourceId:        aws.String(c.scalingResourceID(serviceName)),
	})

	var policies []autoscalingtypes.ScalingPolicy

	for p.HasMorePages() {
		page, err := p.NextPage(ctx)
		if err != nil {
			return nil, fmt.Errorf("describing scaling policies: %w", err)
		}

		policies = append(policies, page.ScalingPolicies...)
	}

	return policies, nil
}

// DescribeScheduledActions returns every scheduled action for a service's desired count.
//
//nomutant:all wiring only; the loop only pages and returns the call's error.
func (c *Cluster) DescribeScheduledActions(ctx context.Context, serviceName string) ([]autoscalingtypes.ScheduledAction, error) {
	p := applicationautoscaling.NewDescribeScheduledActionsPaginator(c.autoscalingClient, &applicationautoscaling.DescribeScheduledActionsInput{
		ServiceNamespace:  autoscalingtypes.ServiceNamespaceEcs,
		ScalableDimension: autoscalingtypes.ScalableDimensionECSServiceDesiredCount,
		ResourceId:        aws.String(c.scalingResourceID(serviceName)),
	})

	var actions []autoscalingtypes.ScheduledAction

	for p.HasMorePages() {
		page, err := p.NextPage(ctx)
		if err != nil {
			return nil, fmt.Errorf("describing scheduled actions: %w", err)
		}

		actions = append(actions, page.ScheduledActions...)
	}

	return actions, nil
}

// SetScalingBounds registers a service's desired count as a scalable target with the given capacities.
//
//nomutant:all wiring only; the one branch returns the Application Auto Scaling call's error.
func (c *Cluster) SetScalingBounds(ctx context.Context, serviceName string, minCapacity, maxCapacity int32) error {
	c.logger.Debug("Setting scaling bounds", "service", serviceName, "min", minCapacity, "max", maxCapacity)

	if _, err := c.autoscalingClient.RegisterScalableTarget(ctx, &applicationautoscaling.RegisterScalableTargetInput{
		ServiceNamespace:  autoscalingtypes.ServiceNamespaceEcs,
		ScalableDimension: autoscalingtypes.ScalableDimensionECSServiceDesiredCount,
		ResourceId:        aws.String(c.scalingResourceID(serviceName)),
		MinCapacity:       aws.Int32(minCapacity),
		MaxCapacity:       aws.Int32(maxCapacity),
	}); err != nil {
		return fmt.Errorf("registering scalable target: %w", err)
	}

	return nil
}

// scalingResourceID is the Application Auto Scaling resource ID of a service.
func (c *Cluster) scalingResourceID(serviceName string) string {
	return fmt.Sprintf("service/%s/%s", c.clusterName, serviceName)
}
