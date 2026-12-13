package cluster

import (
	"context"
	"fmt"
	"iter"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/arn"
	"github.com/aws/aws-sdk-go-v2/service/ecs"
	ecstypes "github.com/aws/aws-sdk-go-v2/service/ecs/types"
)

// TaskDefinitionARNs yields the ARNs of the ACTIVE task definitions in a family, newest first.
// It lists further pages only while the caller keeps iterating, and yields at most one error.
func (c *Cluster) TaskDefinitionARNs(ctx context.Context, family string) iter.Seq2[string, error] {
	return func(yield func(string, error) bool) {
		p := ecs.NewListTaskDefinitionsPaginator(c.ecsClient, &ecs.ListTaskDefinitionsInput{
			FamilyPrefix: aws.String(family),
			Status:       ecstypes.TaskDefinitionStatusActive,
			Sort:         ecstypes.SortOrderDesc,
		})

		for p.HasMorePages() {
			page, err := p.NextPage(ctx)
			if err != nil {
				yield("", fmt.Errorf("listing task definitions: %w", err))

				return
			}

			for _, taskDefinitionARN := range page.TaskDefinitionArns {
				if !yield(taskDefinitionARN, nil) {
					return
				}
			}
		}
	}
}

// ListTasks describes every task of a service with the given desired status.
//
//nomutant:all wiring only; the batching is in chunk and every branch returns an ECS call's error.
func (c *Cluster) ListTasks(ctx context.Context, serviceName string, desired ecstypes.DesiredStatus) ([]ecstypes.Task, error) {
	const maxDescribeTasks = 100

	p := ecs.NewListTasksPaginator(c.ecsClient, &ecs.ListTasksInput{
		Cluster:       aws.String(c.clusterName),
		ServiceName:   aws.String(serviceName),
		DesiredStatus: desired,
	})

	var taskARNs []string

	for p.HasMorePages() {
		page, err := p.NextPage(ctx)
		if err != nil {
			return nil, fmt.Errorf("listing tasks: %w", err)
		}

		taskARNs = append(taskARNs, page.TaskArns...)
	}

	var tasks []ecstypes.Task

	for _, batch := range chunk(taskARNs, maxDescribeTasks) {
		describe, err := c.ecsClient.DescribeTasks(ctx, &ecs.DescribeTasksInput{
			Cluster: aws.String(c.clusterName),
			Tasks:   batch,
		})
		if err != nil {
			return nil, fmt.Errorf("describing tasks: %w", err)
		}

		tasks = append(tasks, describe.Tasks...)
	}

	return tasks, nil
}

// RunTask runs input in the cluster and returns the first task it started.
// It returns ErrRunTaskFailed when ECS reports a failure or starts no task.
//
//nomutant:all wiring only; the result check is in firstRunTask.
func (c *Cluster) RunTask(ctx context.Context, input *ecs.RunTaskInput) (*ecstypes.Task, error) {
	input.Cluster = aws.String(c.clusterName)

	c.logger.Debug("Running task", "taskDefinition", aws.ToString(input.TaskDefinition))

	out, err := c.ecsClient.RunTask(ctx, input)
	if err != nil {
		return nil, fmt.Errorf("running task: %w", err)
	}

	return firstRunTask(out)
}

// firstRunTask returns the first task RunTask started, or ErrRunTaskFailed.
func firstRunTask(out *ecs.RunTaskOutput) (*ecstypes.Task, error) {
	if len(out.Failures) > 0 {
		f := out.Failures[0]

		return nil, fmt.Errorf("%w: %s %s", ErrRunTaskFailed, aws.ToString(f.Reason), aws.ToString(f.Detail))
	}

	if len(out.Tasks) == 0 {
		return nil, ErrRunTaskFailed
	}

	return &out.Tasks[0], nil
}

// WaitTaskRunning waits up to timeout for a task to reach RUNNING.
//
//nomutant:all wiring only; the one branch returns the waiter's error.
func (c *Cluster) WaitTaskRunning(ctx context.Context, taskARN arn.ARN, timeout time.Duration) error {
	waiter := ecs.NewTasksRunningWaiter(c.ecsClient, func(o *ecs.TasksRunningWaiterOptions) {
		o.LogWaitAttempts = true
	})

	if err := waiter.Wait(ctx, c.describeTaskInput(taskARN), timeout); err != nil {
		return fmt.Errorf("waiting for task to start: %w", err)
	}

	return nil
}

// StopTask stops a task, recording reason on it.
//
//nomutant:all wiring only: one AWS call and its error wrapping.
func (c *Cluster) StopTask(ctx context.Context, taskARN arn.ARN, reason string) error {
	c.logger.Debug("Stopping task", "task", taskARN.String())

	if _, err := c.ecsClient.StopTask(ctx, &ecs.StopTaskInput{
		Cluster: aws.String(c.clusterName),
		Task:    aws.String(taskARN.String()),
		Reason:  aws.String(reason),
	}); err != nil {
		return fmt.Errorf("stopping task: %w", err)
	}

	return nil
}

// WaitTaskStopped waits up to timeout for a task to reach STOPPED, and returns it.
//
//nomutant:all wiring only; the task choice is in firstTask.
func (c *Cluster) WaitTaskStopped(ctx context.Context, taskARN arn.ARN, timeout time.Duration) (*ecstypes.Task, error) {
	waiter := ecs.NewTasksStoppedWaiter(c.ecsClient, func(o *ecs.TasksStoppedWaiterOptions) {
		o.LogWaitAttempts = true
	})

	out, err := waiter.WaitForOutput(ctx, c.describeTaskInput(taskARN), timeout)
	if err != nil {
		return nil, fmt.Errorf("waiting for task to stop: %w", err)
	}

	return firstTask(out.Tasks)
}

// firstTask returns the first of the tasks, or ErrTaskNotFound.
func firstTask(tasks []ecstypes.Task) (*ecstypes.Task, error) {
	if len(tasks) == 0 {
		return nil, ErrTaskNotFound
	}

	return &tasks[0], nil
}

func (c *Cluster) describeTaskInput(taskARN arn.ARN) *ecs.DescribeTasksInput {
	return &ecs.DescribeTasksInput{
		Cluster: aws.String(c.clusterName),
		Tasks:   []string{taskARN.String()},
	}
}
