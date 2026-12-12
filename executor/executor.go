// Package executor implements ECS task execution and session management.
package executor

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strconv"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/arn"
	"github.com/aws/aws-sdk-go-v2/service/ecs"
	"github.com/aws/aws-sdk-go-v2/service/kms"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	"github.com/google/uuid"
	"github.com/steveh/ecstoolkit/internal/communicator"
	"github.com/steveh/ecstoolkit/internal/config"
	"github.com/steveh/ecstoolkit/internal/datachannel"
	"github.com/steveh/ecstoolkit/internal/session"
	"github.com/steveh/ecstoolkit/internal/session/portsession"
	"github.com/steveh/ecstoolkit/internal/session/shellsession"
)

var (
	// ErrInvalidARN indicates that the provided ARN is invalid.
	ErrInvalidARN = errors.New("invalid ARN")

	// ErrIncompleteSession indicates that AWS started a session without a session ID or stream URL.
	ErrIncompleteSession = errors.New("session response is missing the session ID or stream URL")

	// ErrInvalidSessionType indicates that the provided session type is invalid.
	ErrInvalidSessionType = errors.New("invalid session type")
)

// PortForwardSessionOptions contains the configuration options for port forwarding sessions.
type PortForwardSessionOptions struct {
	ClusterName        string
	TaskARN            string
	ContainerRuntimeID string
	Host               string
	PortNumber         int
	LocalPortNumber    int
}

// ShellSessionOptions contains the configuration options for executing a shell session.
type ShellSessionOptions struct {
	ClusterName        string
	TaskARN            string
	ContainerName      string
	ContainerRuntimeID string
	Command            string
}

// Executor manages ECS task execution and session management.
type Executor struct {
	ecsClient *ecs.Client
	kmsClient *kms.Client
	ssmClient *ssm.Client
	signer    *communicator.Signer
	logger    *slog.Logger
}

// NewExecutor creates a new Executor instance with the provided AWS clients and logger.
func NewExecutor(ecsClient *ecs.Client, kmsClient *kms.Client, ssmClient *ssm.Client, logger *slog.Logger) *Executor {
	ssmOptions := ssmClient.Options()

	return &Executor{
		ecsClient: ecsClient,
		kmsClient: kmsClient,
		ssmClient: ssmClient,
		signer:    &communicator.Signer{Region: ssmOptions.Region, Credentials: ssmOptions.Credentials},
		logger:    logger,
	}
}

// NewFromConfig creates a new Executor instance using the provided AWS configuration and logger.
func NewFromConfig(cfg aws.Config, logger *slog.Logger) *Executor {
	ecsClient := ecs.NewFromConfig(cfg)
	kmsClient := kms.NewFromConfig(cfg)
	ssmClient := ssm.NewFromConfig(cfg)

	return NewExecutor(ecsClient, kmsClient, ssmClient, logger)
}

// PortForwardSession starts a port forwarding session with the provided options.
//
//nomutant:all wiring only; the document choice is in portForwardDocument.
func (e *Executor) PortForwardSession(ctx context.Context, options *PortForwardSessionOptions) error {
	targetID, err := buildTargetID(options.ClusterName, options.TaskARN, options.ContainerRuntimeID)
	if err != nil {
		return err
	}

	documentName, params := portForwardDocument(options)

	e.logger.Debug("Starting port forwarding session", "taskARN", options.TaskARN, "containerRuntimeID", options.ContainerRuntimeID, "documentName", documentName, "port", options.PortNumber, "localPort", options.LocalPortNumber, "host", options.Host)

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

	sess, err := e.newSession(targetID, ss.SessionId, ss.StreamUrl, ss.TokenValue)
	if err != nil {
		return err
	}

	if err := e.initSession(ctx, sess); err != nil {
		return err
	}

	return nil
}

// ShellSession starts a shell session with the provided options.
//
//nomutant:all wiring only; the target ID is built in buildTargetID and every branch returns a call's error.
func (e *Executor) ShellSession(ctx context.Context, options *ShellSessionOptions) error {
	targetID, err := buildTargetID(options.ClusterName, options.TaskARN, options.ContainerRuntimeID)
	if err != nil {
		return err
	}

	e.logger.Debug("Executing ECS command", "taskARN", options.TaskARN, "containerName", options.ContainerName, "command", options.Command)

	ex, err := e.ecsClient.ExecuteCommand(ctx, &ecs.ExecuteCommandInput{
		Cluster:     aws.String(options.ClusterName),
		Task:        aws.String(options.TaskARN),
		Container:   aws.String(options.ContainerName),
		Command:     aws.String(options.Command),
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

	sess, err := e.newSession(targetID, ex.Session.SessionId, ex.Session.StreamUrl, ex.Session.TokenValue)
	if err != nil {
		return err
	}

	if err := e.initSession(ctx, sess); err != nil {
		return err
	}

	return nil
}

// newSession builds a session from the fields AWS returned. A missing token is sent as an empty one.
func (e *Executor) newSession(targetID string, sessionIDPtr, streamURLPtr, tokenValue *string) (*session.Session, error) {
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

	sess, err := session.NewSession(e.ssmClient, dataChannel, sessionID, e.logger)
	if err != nil {
		return nil, fmt.Errorf("new session: %w", err)
	}

	return sess, nil
}

//nomutant:all wiring only; the plugin choice is in newSessionPlugin and the error handling in handlersError.
func (e *Executor) initSession(ctx context.Context, sess *session.Session) error {
	e.logger.Debug("Opening data channel")

	sessionType, err := sess.OpenDataChannel(ctx)
	if err != nil {
		return fmt.Errorf("opening data channel: %w", err)
	}

	e.logger.Debug("Initializing session", "sessionType", sessionType)

	sessionSubType, err := newSessionPlugin(e.logger, sess, sessionType)
	if err != nil {
		return err
	}

	return handlersError(sessionSubType.SetSessionHandlers(ctx))
}

// newSessionPlugin returns the plugin for a session type.
//
//nolint:ireturn // the plugin type depends on the session type
func newSessionPlugin(logger *slog.Logger, sess session.ISessionSupport, sessionType string) (session.ISessionPlugin, error) {
	var (
		plugin session.ISessionPlugin
		err    error
	)

	switch sessionType {
	case config.ShellPluginName:
		plugin, err = shellsession.NewShellSession(logger, sess)
	case config.PortPluginName:
		plugin, err = portsession.NewPortSession(logger, sess)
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
func portForwardDocument(options *PortForwardSessionOptions) (string, map[string][]string) {
	params := map[string][]string{
		"portNumber":      {strconv.Itoa(options.PortNumber)},
		"localPortNumber": {strconv.Itoa(options.LocalPortNumber)},
	}

	if options.Host == "" {
		return "AWS-StartPortForwardingSession", params
	}

	params["host"] = []string{options.Host}

	return "AWS-StartPortForwardingSessionToRemoteHost", params
}

func buildTargetID(clusterName, taskARN, containerRuntimeID string) (string, error) {
	parsedARN, err := arn.Parse(taskARN)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrInvalidARN, err)
	}

	// if we could guarantee the task ARN was in the newer long format we could extract the cluster name from there
	taskResourceParts := strings.Split(parsedARN.Resource, "/")
	if len(taskResourceParts) < 3 { //nolint:mnd
		return "", fmt.Errorf("%w: invalid resource ID: %s", ErrInvalidARN, parsedARN.Resource)
	}

	taskID := taskResourceParts[2]

	return fmt.Sprintf("ecs:%s_%s_%s", clusterName, taskID, containerRuntimeID), nil
}
