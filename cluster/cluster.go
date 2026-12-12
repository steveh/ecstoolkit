// Package cluster provides functionality for managing AWS ECS clusters, including
// service management, task definitions, and container operations.
package cluster

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/arn"
	"github.com/aws/aws-sdk-go-v2/service/applicationautoscaling"
	"github.com/aws/aws-sdk-go-v2/service/ecs"
	ecstypes "github.com/aws/aws-sdk-go-v2/service/ecs/types"
	"github.com/aws/aws-sdk-go-v2/service/sts"
)

var (
	// ErrServiceNotFound is returned when a requested service cannot be found in the cluster.
	ErrServiceNotFound = errors.New("service not found")
	// ErrNoTasks is returned when there are no running tasks in the service.
	ErrNoTasks = errors.New("no tasks running")
	// ErrInvalidTaskDefinition is returned when the task definition ARN format is not valid.
	ErrInvalidTaskDefinition = errors.New("invalid task definition ARN")
	// ErrTaskNotFound is returned when a task waited on is not found.
	ErrTaskNotFound = errors.New("task not found")
	// ErrRunTaskFailed is returned when RunTask reports a failure or starts no task.
	ErrRunTaskFailed = errors.New("run task failed")
)

// ServiceTaskDefinition represents a service and its associated task definition.
type ServiceTaskDefinition struct {
	Service        ecstypes.Service
	TaskDefinition ecstypes.TaskDefinition
}

// Cluster represents an AWS ECS cluster with methods for managing services and tasks.
type Cluster struct {
	ecsClient         *ecs.Client
	stsClient         *sts.Client
	autoscalingClient *applicationautoscaling.Client
	clusterName       string
	region            string
	logger            *slog.Logger

	// identityMu guards partition and accountID, cached from the first successful GetCallerIdentity.
	identityMu sync.Mutex
	partition  string
	accountID  string
}

// New creates a Cluster for the named ECS cluster with clients built from awsCfg.
func New(awsCfg aws.Config, clusterName string, logger *slog.Logger) *Cluster {
	ecsClient := ecs.NewFromConfig(awsCfg)
	stsClient := sts.NewFromConfig(awsCfg)
	autoscalingClient := applicationautoscaling.NewFromConfig(awsCfg)

	return &Cluster{
		region:            awsCfg.Region,
		ecsClient:         ecsClient,
		stsClient:         stsClient,
		autoscalingClient: autoscalingClient,
		clusterName:       clusterName,
		logger:            logger.With("subsystem", "Cluster"),
	}
}

// chunk splits a slice into chunks of the specified size.
func chunk[T any](slice []T, size int) [][]T {
	if size <= 0 {
		return [][]T{slice}
	}

	var chunks [][]T

	for i := 0; i < len(slice); i += size {
		end := min(i+size, len(slice))
		chunks = append(chunks, slice[i:end])
	}

	return chunks
}

// DescribeAllServices returns a list of all services in the cluster.
//
//nomutant:all wiring only; the batching is in chunk and both branches return an ECS call's error.
func (c *Cluster) DescribeAllServices(ctx context.Context) ([]ecstypes.Service, error) {
	const (
		MaxListServices     = 100
		MaxDescribeServices = 10
	)

	p := ecs.NewListServicesPaginator(c.ecsClient, &ecs.ListServicesInput{
		Cluster:            aws.String(c.clusterName),
		SchedulingStrategy: ecstypes.SchedulingStrategyReplica,
		MaxResults:         aws.Int32(MaxListServices),
	})

	var services []ecstypes.Service

	for p.HasMorePages() {
		page, err := p.NextPage(ctx)
		if err != nil {
			return nil, fmt.Errorf("getting next page: %w", err)
		}

		chunks := chunk(page.ServiceArns, MaxDescribeServices)
		for _, chunk := range chunks {
			c.logger.Debug("Describing services", "len", len(chunk))

			describe, err := c.ecsClient.DescribeServices(ctx, &ecs.DescribeServicesInput{
				Cluster:  aws.String(c.clusterName),
				Services: chunk,
			})
			if err != nil {
				return nil, fmt.Errorf("describing services: %w", err)
			}

			services = append(services, describe.Services...)
		}
	}

	return services, nil
}

// DescribeTaskDefinition describes a task definition, with its tags. taskDefinition is a family, family:revision or an ARN.
//
//nomutant:all wiring only; the one branch returns the ECS call's error.
func (c *Cluster) DescribeTaskDefinition(ctx context.Context, taskDefinition string) (*ecs.DescribeTaskDefinitionOutput, error) {
	c.logger.Debug("Describing task definition", "taskDefinition", taskDefinition)

	describe, err := c.ecsClient.DescribeTaskDefinition(ctx, &ecs.DescribeTaskDefinitionInput{
		TaskDefinition: aws.String(taskDefinition),
		Include:        []ecstypes.TaskDefinitionField{ecstypes.TaskDefinitionFieldTags},
	})
	if err != nil {
		return nil, fmt.Errorf("describing task definition: %w", err)
	}

	return describe, nil
}

// ReplaceTaskDefinitionTag updates the image tag in a task definition.
//
//nomutant:all wiring only; the tag replacement is in replaceImageTags.
func (c *Cluster) ReplaceTaskDefinitionTag(ctx context.Context, taskDefinitionARN arn.ARN, replacer func(repo, image, tag string) string) (arn.ARN, error) {
	family, _, err := splitTaskDefinitionARN(taskDefinitionARN)
	if err != nil {
		return arn.ARN{}, fmt.Errorf("split task definition arn: %w", err)
	}

	describe, err := c.DescribeTaskDefinition(ctx, family)
	if err != nil {
		return arn.ARN{}, err
	}

	taskDefinition := describe.TaskDefinition
	containerDefinitions := taskDefinition.ContainerDefinitions

	replaceImageTags(containerDefinitions, replacer)

	c.logger.Debug("Registering task definition", "family", family)

	register, err := c.ecsClient.RegisterTaskDefinition(ctx, &ecs.RegisterTaskDefinitionInput{
		Family:                  taskDefinition.Family,
		Cpu:                     taskDefinition.Cpu,
		EphemeralStorage:        taskDefinition.EphemeralStorage,
		ExecutionRoleArn:        taskDefinition.ExecutionRoleArn,
		InferenceAccelerators:   taskDefinition.InferenceAccelerators,
		IpcMode:                 taskDefinition.IpcMode,
		Memory:                  taskDefinition.Memory,
		NetworkMode:             taskDefinition.NetworkMode,
		PidMode:                 taskDefinition.PidMode,
		PlacementConstraints:    taskDefinition.PlacementConstraints,
		ProxyConfiguration:      taskDefinition.ProxyConfiguration,
		RequiresCompatibilities: taskDefinition.RequiresCompatibilities,
		RuntimePlatform:         taskDefinition.RuntimePlatform,
		Volumes:                 taskDefinition.Volumes,
		TaskRoleArn:             taskDefinition.TaskRoleArn,
		ContainerDefinitions:    containerDefinitions,
		Tags:                    describe.Tags,
	})
	if err != nil {
		return arn.ARN{}, fmt.Errorf("registering task definition: %w", err)
	}

	replacementARN, err := arn.Parse(*register.TaskDefinition.TaskDefinitionArn)
	if err != nil {
		return arn.ARN{}, fmt.Errorf("parsing replacement task definition arn: %w", err)
	}

	return replacementARN, nil
}

// Deploy updates a service with a new task definition.
//
//nomutant:all wiring only; the one branch returns the ECS call's error.
func (c *Cluster) Deploy(ctx context.Context, serviceName string, taskDefinitionARN arn.ARN) error {
	c.logger.Debug("Updating service", "service", serviceName, "taskDefinitionARN", taskDefinitionARN.String())

	_, err := c.ecsClient.UpdateService(ctx, &ecs.UpdateServiceInput{
		Cluster:            aws.String(c.clusterName),
		Service:            aws.String(serviceName),
		TaskDefinition:     aws.String(taskDefinitionARN.String()),
		ForceNewDeployment: true,
	})
	if err != nil {
		return fmt.Errorf("update service: %w", err)
	}

	return nil
}

// GetFirstTaskARN returns the ARN of the first running task for a service.
//
//nomutant:all wiring only; the ARN choice and parsing is in firstTaskARN.
func (c *Cluster) GetFirstTaskARN(ctx context.Context, serviceName string) (arn.ARN, error) {
	c.logger.Debug("Listing tasks", "service", serviceName)

	listTasks, err := c.ecsClient.ListTasks(ctx, &ecs.ListTasksInput{
		Cluster:       aws.String(c.clusterName),
		ServiceName:   aws.String(serviceName),
		DesiredStatus: ecstypes.DesiredStatusRunning,
	})
	if err != nil {
		return arn.ARN{}, fmt.Errorf("listing tasks: %w", err)
	}

	return firstTaskARN(listTasks.TaskArns)
}

// firstTaskARN parses the first of the task ARNs.
func firstTaskARN(taskARNs []string) (arn.ARN, error) {
	if len(taskARNs) == 0 {
		return arn.ARN{}, ErrNoTasks
	}

	parsedARN, err := arn.Parse(taskARNs[0])
	if err != nil {
		return arn.ARN{}, fmt.Errorf("parsing task ARN: %w", err)
	}

	return parsedARN, nil
}

// DescribeServiceTaskDefinitions returns all services and their associated task definitions.
//
//nomutant:all wiring only; both branches return an ECS call's error.
func (c *Cluster) DescribeServiceTaskDefinitions(ctx context.Context) ([]ServiceTaskDefinition, error) {
	services, err := c.DescribeAllServices(ctx)
	if err != nil {
		return nil, err
	}

	results := make([]ServiceTaskDefinition, 0, len(services))

	for _, service := range services {
		describe, err := c.DescribeTaskDefinition(ctx, *service.TaskDefinition)
		if err != nil {
			return nil, err
		}

		results = append(results, ServiceTaskDefinition{
			Service:        service,
			TaskDefinition: *describe.TaskDefinition,
		})
	}

	return results, nil
}

// DescribeService retrieves the details of a specific service in the cluster.
//
//nomutant:all wiring only; the not found check is in firstService.
func (c *Cluster) DescribeService(ctx context.Context, serviceName string) (*ecstypes.Service, error) {
	c.logger.Debug("Describing service", "service", serviceName)

	describe, err := c.ecsClient.DescribeServices(ctx, &ecs.DescribeServicesInput{
		Cluster:  &c.clusterName,
		Services: []string{serviceName},
	})
	if err != nil {
		return nil, fmt.Errorf("describe services: %w", err)
	}

	return firstService(describe.Services)
}

// firstService returns the first of the services.
func firstService(services []ecstypes.Service) (*ecstypes.Service, error) {
	if len(services) == 0 {
		return nil, ErrServiceNotFound
	}

	return &services[0], nil
}

// Restart restarts a service by forcing a new deployment.
//
//nomutant:all wiring only; the one branch returns the ECS call's error.
func (c *Cluster) Restart(ctx context.Context, serviceName string) error {
	c.logger.Debug("Updating service", "service", serviceName)

	if _, err := c.ecsClient.UpdateService(ctx, &ecs.UpdateServiceInput{
		Cluster:            &c.clusterName,
		Service:            &serviceName,
		ForceNewDeployment: true,
	}); err != nil {
		return fmt.Errorf("forcing new deployment: %w", err)
	}

	return nil
}

// AggregateLogGroupARNs aggregates the log group ARNs from the task definitions of the provided services.
//
//nomutant:all wiring only; the log group selection is in addAwslogsGroups.
func (c *Cluster) AggregateLogGroupARNs(ctx context.Context, services []ecstypes.Service) ([]string, error) {
	logGroupNames := make(map[string]struct{})

	for _, service := range services {
		taskDef, err := c.DescribeTaskDefinition(ctx, *service.TaskDefinition)
		if err != nil {
			return nil, err
		}

		addAwslogsGroups(logGroupNames, taskDef.TaskDefinition.ContainerDefinitions)
	}

	partition, accountID, err := c.callerIdentity(ctx)
	if err != nil {
		return nil, err
	}

	logGroupARNs := make([]string, 0, len(logGroupNames))

	for logGroupName := range logGroupNames {
		c.logger.Debug("Found log group", "logGroupName", logGroupName)

		logGroupARN := fmt.Sprintf("arn:%s:logs:%s:%s:log-group:%s", partition, c.region, accountID, logGroupName)
		logGroupARNs = append(logGroupARNs, logGroupARN)
	}

	return logGroupARNs, nil
}

// addAwslogsGroups adds the awslogs-group of each container that logs with the awslogs driver.
func addAwslogsGroups(names map[string]struct{}, containers []ecstypes.ContainerDefinition) {
	for _, container := range containers {
		if container.LogConfiguration == nil {
			continue
		}

		if container.LogConfiguration.LogDriver != ecstypes.LogDriverAwslogs {
			continue
		}

		if group, ok := container.LogConfiguration.Options["awslogs-group"]; ok {
			names[group] = struct{}{}
		}
	}
}

// SetDesiredCount sets the desired task count of a service.
//
//nomutant:all wiring only; the one branch returns the ECS call's error.
func (c *Cluster) SetDesiredCount(ctx context.Context, serviceName string, desiredCount int32) error {
	c.logger.Debug("Setting desired count", "service", serviceName, "desiredCount", desiredCount)

	if _, err := c.ecsClient.UpdateService(ctx, &ecs.UpdateServiceInput{
		Cluster:      &c.clusterName,
		Service:      &serviceName,
		DesiredCount: aws.Int32(desiredCount),
	}); err != nil {
		return fmt.Errorf("updating desired count: %w", err)
	}

	return nil
}

// callerIdentity returns the caller's partition and account ID, asking STS on the first call and caching only a successful answer.
func (c *Cluster) callerIdentity(ctx context.Context) (string, string, error) {
	c.identityMu.Lock()
	defer c.identityMu.Unlock()

	if c.accountID != "" {
		return c.partition, c.accountID, nil
	}

	c.logger.Debug("Getting caller identity")

	res, err := c.stsClient.GetCallerIdentity(ctx, &sts.GetCallerIdentityInput{})
	if err != nil {
		return "", "", fmt.Errorf("get caller identity: %w", err)
	}

	callerARN, err := arn.Parse(aws.ToString(res.Arn))
	if err != nil {
		return "", "", fmt.Errorf("parse caller ARN: %w", err)
	}

	c.partition, c.accountID = callerARN.Partition, aws.ToString(res.Account)

	return c.partition, c.accountID, nil
}

// replaceImageTags sets each container's image tag to what replacer returns for it.
// An image pinned by digest is left alone, and so is an image for which replacer returns its current tag or "".
func replaceImageTags(containers []ecstypes.ContainerDefinition, replacer func(repo, image, tag string) string) {
	for i, container := range containers {
		uri := aws.ToString(container.Image)
		if uri == "" || strings.Contains(uri, "@") {
			continue
		}

		name, repo, image, tag := splitImage(uri)

		replacement := replacer(repo, image, tag)
		if replacement == "" || replacement == tag {
			continue
		}

		containers[i].Image = aws.String(name + ":" + replacement)
	}
}

// splitImage splits an image reference into its name (everything before the tag), the repository host
// (the first path component, if there is more than one), the image path and the tag.
// The tag separator is the last ":" after the last "/", so a registry port is not mistaken for a tag.
func splitImage(uri string) (string, string, string, string) {
	name, tag := uri, ""
	if i := strings.LastIndex(uri, ":"); i > strings.LastIndex(uri, "/") {
		name, tag = uri[:i], uri[i+1:]
	}

	repo, image, ok := strings.Cut(name, "/")
	if !ok {
		repo, image = "", name
	}

	return name, repo, image, tag
}

func splitTaskDefinitionARN(taskDefinitionARN arn.ARN) (string, int, error) {
	taskDefinitionResource := strings.Split(taskDefinitionARN.Resource, "/")
	if len(taskDefinitionResource) < 2 { //nolint:mnd
		return "", 0, fmt.Errorf("%w: splitting resource: %s", ErrInvalidTaskDefinition, taskDefinitionARN.Resource)
	}

	resourceParts := strings.Split(taskDefinitionResource[1], ":")
	if len(resourceParts) < 2 { //nolint:mnd
		return "", 0, fmt.Errorf("%w: splitting family and revision: %s", ErrInvalidTaskDefinition, taskDefinitionResource[1])
	}

	family := resourceParts[0]

	revision, err := strconv.ParseInt(resourceParts[1], 10, 64)
	if err != nil {
		return "", 0, fmt.Errorf("parsing revision: %w", err)
	}

	return family, int(revision), nil
}
