// Package executor connects to containers in ECS tasks through SSM sessions.
package executor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/arn"
	"github.com/aws/aws-sdk-go-v2/service/ecs"
	ecstypes "github.com/aws/aws-sdk-go-v2/service/ecs/types"
	"github.com/aws/aws-sdk-go-v2/service/kms"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	"github.com/google/uuid"
	"github.com/steveh/ecstoolkit/internal/communicator"
	"github.com/steveh/ecstoolkit/internal/config"
	"github.com/steveh/ecstoolkit/internal/datachannel"
	"github.com/steveh/ecstoolkit/internal/session"
	"github.com/steveh/ecstoolkit/internal/session/portsession"
	"github.com/steveh/ecstoolkit/internal/session/sessionutil"
	"github.com/steveh/ecstoolkit/internal/session/shellsession"
)

var (
	// ErrInvalidARN indicates that the provided ARN is invalid.
	ErrInvalidARN = errors.New("invalid ARN")

	// ErrIncompleteSession indicates that AWS started a session without a session ID or stream URL.
	ErrIncompleteSession = errors.New("session response is missing the session ID or stream URL")

	// ErrInvalidSessionType indicates that the provided session type is invalid.
	ErrInvalidSessionType = errors.New("invalid session type")

	// ErrTaskNotFound indicates that the target task does not exist.
	ErrTaskNotFound = errors.New("task not found")

	// ErrContainerNotFound indicates that the target task has no running container with the target name.
	ErrContainerNotFound = errors.New("container not found")

	// ErrAgentTaskStopped indicates the task stopped before its Execute Command agent became ready.
	ErrAgentTaskStopped = errors.New("task stopped before exec agent became ready")
)

const agentPollInterval = 3 * time.Second //nomutant:arithmetic-base constant, evaluated at compile time so coverage never reaches this line

// Target names one container in a running task.
type Target struct {
	ClusterName   string
	TaskARN       arn.ARN
	ContainerName string
}

// IO is where a session reads input, writes output and gets control signals.
// The zero value uses os.Stdin, os.Stdout and signal.Notify.
type IO struct {
	Stdin   io.Reader
	Stdout  io.Writer
	Signals <-chan os.Signal
}

// streams returns o with os.Stdin and os.Stdout in place of a nil reader or writer.
func (o IO) streams() sessionutil.IO {
	streams := sessionutil.IO{Stdin: o.Stdin, Stdout: o.Stdout, Signals: o.Signals}

	if streams.Stdin == nil {
		streams.Stdin = os.Stdin
	}

	if streams.Stdout == nil {
		streams.Stdout = os.Stdout
	}

	return streams
}

// ShellOptions configures a shell session.
type ShellOptions struct {
	Target  Target
	Command []string
	IO      IO
}

// PortForwardOptions configures a port forwarding session.
type PortForwardOptions struct {
	Target     Target
	Host       string // empty forwards to the container itself
	RemotePort int
	LocalPort  int
	IO         IO
}

// Executor connects to containers in ECS tasks.
type Executor struct {
	ecsClient *ecs.Client
	kmsClient *kms.Client
	ssmClient *ssm.Client
	signer    *communicator.Signer
	logger    *slog.Logger
}

// New creates an Executor with clients built from cfg.
func New(cfg aws.Config, logger *slog.Logger) *Executor {
	ssmClient := ssm.NewFromConfig(cfg)
	ssmOptions := ssmClient.Options()

	return &Executor{
		ecsClient: ecs.NewFromConfig(cfg),
		kmsClient: kms.NewFromConfig(cfg),
		ssmClient: ssmClient,
		signer:    &communicator.Signer{Region: ssmOptions.Region, Credentials: ssmOptions.Credentials},
		logger:    logger,
	}
}

// PortForward forwards a local port to a port in the target container, or to a host reachable from it.
//
//nomutant:all wiring only; the document choice is in portForwardDocument.
func (e *Executor) PortForward(ctx context.Context, options *PortForwardOptions) error {
	targetID, err := e.targetID(ctx, options.Target)
	if err != nil {
		return err
	}

	documentName, params := portForwardDocument(options)

	e.logger.Debug("Starting port forwarding session", "taskARN", options.Target.TaskARN.String(), "documentName", documentName, "port", options.RemotePort, "localPort", options.LocalPort, "host", options.Host)

	ss, err := e.ssmClient.StartSession(ctx, &ssm.StartSessionInput{
		Target:       aws.String(targetID),
		DocumentName: aws.String(documentName),
		Parameters:   params,
	}, func(o *ssm.Options) {
		o.RetryMaxAttempts = 10
	})
	if err != nil {
		return fmt.Errorf("start session: %w", err)
	}

	streams := options.IO.streams()

	sess, err := e.newSession(targetID, ss.SessionId, ss.StreamUrl, ss.TokenValue, streams.Stdout)
	if err != nil {
		return err
	}

	return e.initSession(ctx, sess, streams)
}

// Shell runs a command in the target container in an interactive shell session.
//
//nomutant:all wiring only; the target ID is built in buildTargetID and the command in shellCommand.
func (e *Executor) Shell(ctx context.Context, options *ShellOptions) error {
	targetID, err := e.targetID(ctx, options.Target)
	if err != nil {
		return err
	}

	command := shellCommand(options.Command)

	e.logger.Debug("Executing ECS command", "taskARN", options.Target.TaskARN.String(), "containerName", options.Target.ContainerName, "command", command)

	ex, err := e.ecsClient.ExecuteCommand(ctx, &ecs.ExecuteCommandInput{
		Cluster:     aws.String(options.Target.ClusterName),
		Task:        aws.String(options.Target.TaskARN.String()),
		Container:   aws.String(options.Target.ContainerName),
		Command:     aws.String(command),
		Interactive: true,
	}, func(o *ecs.Options) {
		o.RetryMaxAttempts = 10
	})
	if err != nil {
		return fmt.Errorf("execute command: %w", err)
	}

	if ex.Session == nil {
		return ErrIncompleteSession
	}

	streams := options.IO.streams()

	sess, err := e.newSession(targetID, ex.Session.SessionId, ex.Session.StreamUrl, ex.Session.TokenValue, streams.Stdout)
	if err != nil {
		return err
	}

	return e.initSession(ctx, sess, streams)
}

// WaitForAgent polls the target task until the Execute Command agent in the target container is RUNNING.
// The agent starts after the task reaches RUNNING, so a new task needs this before Shell or PortForward.
//
//nomutant:all poll loop and AWS call only; agentReady holds the logic.
func (e *Executor) WaitForAgent(ctx context.Context, target Target) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(agentPollInterval):
		}

		tasks, err := e.describeTask(ctx, target)
		if err != nil {
			return err
		}

		ready, err := agentReady(tasks, target.ContainerName)
		if err != nil || ready {
			return err
		}
	}
}

// targetID resolves the SSM target ID of the target container.
//
//nomutant:all wiring only; the ID is built in containerRuntimeID and buildTargetID.
func (e *Executor) targetID(ctx context.Context, target Target) (string, error) {
	tasks, err := e.describeTask(ctx, target)
	if err != nil {
		return "", err
	}

	runtimeID, err := containerRuntimeID(tasks, target.ContainerName)
	if err != nil {
		return "", err
	}

	return buildTargetID(target.ClusterName, target.TaskARN, runtimeID)
}

//nomutant:all wiring only; the one branch returns the ECS call's error.
func (e *Executor) describeTask(ctx context.Context, target Target) ([]ecstypes.Task, error) {
	e.logger.Debug("Describing task", "taskARN", target.TaskARN.String())

	describe, err := e.ecsClient.DescribeTasks(ctx, &ecs.DescribeTasksInput{
		Cluster: aws.String(target.ClusterName),
		Tasks:   []string{target.TaskARN.String()},
	})
	if err != nil {
		return nil, fmt.Errorf("describing tasks: %w", err)
	}

	return describe.Tasks, nil
}

// newSession builds a session from the fields AWS returned. A missing token is sent as an empty one.
func (e *Executor) newSession(targetID string, sessionIDPtr, streamURLPtr, tokenValue *string, out io.Writer) (*session.Session, error) {
	if sessionIDPtr == nil || streamURLPtr == nil {
		return nil, ErrIncompleteSession
	}

	sessionID, streamURL := *sessionIDPtr, *streamURLPtr

	clientID, err := uuid.NewRandom()
	if err != nil {
		return nil, fmt.Errorf("generate UUID: %w", err)
	}

	wsChannel, err := communicator.NewWebSocketChannel(streamURL, aws.ToString(tokenValue), e.signer, e.logger)
	if err != nil {
		return nil, fmt.Errorf("creating websocket channel: %w", err)
	}

	encryptorBuilder, err := datachannel.NewKMSEncryptorBuilder(
		e.kmsClient,
		e.logger,
	)
	if err != nil {
		return nil, fmt.Errorf("creating encryptor builder: %w", err)
	}

	dataChannel, err := datachannel.NewDataChannel(
		wsChannel,
		encryptorBuilder,
		clientID.String(),
		sessionID,
		targetID,
		e.logger,
	)
	if err != nil {
		return nil, fmt.Errorf("creating data channel: %w", err)
	}

	sess, err := session.NewSession(e.ssmClient, dataChannel, sessionID, e.logger, out)
	if err != nil {
		return nil, fmt.Errorf("new session: %w", err)
	}

	return sess, nil
}

//nomutant:all wiring only; the plugin choice is in newSessionPlugin and the error handling in handlersError.
func (e *Executor) initSession(ctx context.Context, sess *session.Session, streams sessionutil.IO) error {
	e.logger.Debug("Opening data channel")

	sessionType, err := sess.OpenDataChannel(ctx)
	if err != nil {
		return fmt.Errorf("opening data channel: %w", err)
	}

	e.logger.Debug("Initializing session", "sessionType", sessionType)

	sessionSubType, err := newSessionPlugin(e.logger, sess, sessionType, streams)
	if err != nil {
		return err
	}

	return handlersError(sessionSubType.SetSessionHandlers(ctx))
}

// newSessionPlugin returns the plugin for a session type.
//
//nolint:ireturn // the plugin type depends on the session type
func newSessionPlugin(logger *slog.Logger, sess session.ISessionSupport, sessionType string, streams sessionutil.IO) (session.ISessionPlugin, error) {
	var (
		plugin session.ISessionPlugin
		err    error
	)

	switch sessionType {
	case config.ShellPluginName:
		plugin, err = shellsession.NewShellSession(logger, sess, streams)
	case config.PortPluginName:
		plugin, err = portsession.NewPortSession(logger, sess, streams.Signals)
	default:
		return nil, fmt.Errorf("%w: %s", ErrInvalidSessionType, sessionType)
	}

	if err != nil {
		return nil, fmt.Errorf("creating session subtype: %w", err)
	}

	return plugin, nil
}

// handlersError returns the error a session's handlers ended with, ignoring a closed connection.
func handlersError(err error) error {
	if err == nil || errors.Is(err, net.ErrClosed) {
		return nil
	}

	return fmt.Errorf("ending with error: %w", err)
}

// portForwardDocument returns the SSM document and its parameters for a port forwarding session.
func portForwardDocument(options *PortForwardOptions) (string, map[string][]string) {
	params := map[string][]string{
		"portNumber":      {strconv.Itoa(options.RemotePort)},
		"localPortNumber": {strconv.Itoa(options.LocalPort)},
	}

	if options.Host == "" {
		return "AWS-StartPortForwardingSession", params
	}

	params["host"] = []string{options.Host}

	return "AWS-StartPortForwardingSessionToRemoteHost", params
}

func buildTargetID(clusterName string, taskARN arn.ARN, containerRuntimeID string) (string, error) {
	// if we could guarantee the task ARN was in the newer long format we could extract the cluster name from there
	taskResourceParts := strings.Split(taskARN.Resource, "/")
	if len(taskResourceParts) < 3 { //nolint:mnd
		return "", fmt.Errorf("%w: invalid resource ID: %s", ErrInvalidARN, taskARN.Resource)
	}

	taskID := taskResourceParts[2]

	return fmt.Sprintf("ecs:%s_%s_%s", clusterName, taskID, containerRuntimeID), nil
}

// containerRuntimeID returns the runtime ID of the named container in the tasks.
func containerRuntimeID(tasks []ecstypes.Task, containerName string) (string, error) {
	if len(tasks) == 0 {
		return "", ErrTaskNotFound
	}

	for _, t := range tasks {
		for _, c := range t.Containers {
			if c.Name == nil || c.RuntimeId == nil {
				continue
			}

			if *c.Name == containerName {
				return *c.RuntimeId, nil
			}
		}
	}

	return "", ErrContainerNotFound
}

// shellCommand joins command into one shell string, single-quoting every argument after the first.
func shellCommand(command []string) string {
	escapedCommandParts := make([]string, len(command))

	for i, part := range command {
		escapedPart := part
		if i > 0 {
			escapedPart = "'" + strings.ReplaceAll(part, "'", `'\''`) + "'"
		}

		escapedCommandParts[i] = escapedPart
	}

	return strings.Join(escapedCommandParts, " ")
}

// agentReady reports whether the Execute Command agent for containerName
// is RUNNING in the first task, or ErrAgentTaskStopped if the task stopped.
func agentReady(tasks []ecstypes.Task, containerName string) (bool, error) {
	if len(tasks) == 0 {
		return false, nil
	}

	task := tasks[0]

	if aws.ToString(task.LastStatus) == "STOPPED" {
		return false, ErrAgentTaskStopped
	}

	for _, container := range task.Containers {
		if aws.ToString(container.Name) != containerName {
			continue
		}

		for _, agent := range container.ManagedAgents {
			if agent.Name == ecstypes.ManagedAgentNameExecuteCommandAgent &&
				aws.ToString(agent.LastStatus) == "RUNNING" {
				return true, nil
			}
		}
	}

	return false, nil
}
