// Package portsession starts port session.
package portsession

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/steveh/ecstoolkit/internal/config"
	"github.com/steveh/ecstoolkit/internal/jsonutil"
	"github.com/steveh/ecstoolkit/internal/message"
	"github.com/steveh/ecstoolkit/internal/session"
	"github.com/steveh/ecstoolkit/internal/session/sessionutil"
	"github.com/steveh/ecstoolkit/internal/version"
	"github.com/steveh/ecstoolkit/log"
)

const (
	// LocalPortForwardingType represents the type for local port forwarding.
	LocalPortForwardingType = "LocalPortForwarding"
)

// PortSession represents a session for port forwarding.
type PortSession struct {
	session         session.ISessionTypeSupport
	portParameters  PortParameters
	portSessionType IPortSession
	logger          *slog.Logger
}

var _ session.ISessionPlugin = (*PortSession)(nil)

// IPortSession defines the interface for port session operations.
type IPortSession interface {
	IsStreamNotSet() (status bool)
	terminate(ctx context.Context) (err error)
	InitializeStreams(ctx context.Context, agentVersion string) (err error)
	ReadStream(ctx context.Context) (err error)
	WriteStream(outputMessage message.ClientMessage) (err error)
	Stop() error
}

// PortParameters contains the configuration parameters for port forwarding.
type PortParameters struct {
	PortNumber          string `json:"portNumber"`
	LocalPortNumber     string `json:"localPortNumber"`
	LocalUnixSocket     string `json:"localUnixSocket"`
	LocalConnectionType string `json:"localConnectionType"`
	Type                string `json:"type"`
}

// ErrUnsupportedPortType is returned for a session whose port type is not LocalPortForwarding.
var ErrUnsupportedPortType = errors.New("unsupported port session type")

// NewPortSession initializes a new port session.
func NewPortSession(logger *slog.Logger, sess session.ISessionSupport) (*PortSession, error) {
	s := &PortSession{
		session: sess,
		logger:  logger.With("subsystem", "PortSession"),
	}

	if err := jsonutil.Remarshal(sess.GetSessionProperties(), &s.portParameters); err != nil {
		return nil, fmt.Errorf("remarshalling session properties: %w", err)
	}

	if s.portParameters.Type != LocalPortForwardingType {
		return nil, fmt.Errorf("%w: %q", ErrUnsupportedPortType, s.portParameters.Type)
	}

	muxSupported, err := version.DoesAgentSupportTCPMultiplexing(sess.GetAgentVersion())
	if err != nil { //nomutant:conditionals-negation only chooses whether to log
		logger.Error("Checking agent version for TCP multiplexing support", "error", err)
	}

	if muxSupported {
		logger.Debug("Using TCP multiplexing port session")
		s.portSessionType = NewMuxPortForwarding(sess, s.portParameters, logger)
	} else {
		logger.Debug("Using basic port session")
		s.portSessionType = NewBasicPortForwarding(sess, s.portParameters, logger)
	}

	sess.RegisterOutputStreamHandler(s.ProcessStreamMessagePayload, true)

	sess.RegisterStopHandler(s.Stop)

	sess.RegisterIncomingMessageHandler(func(input []byte) {
		if !s.portSessionType.IsStreamNotSet() {
			return
		}

		outputMessage := &message.ClientMessage{}
		if err := outputMessage.DeserializeClientMessage(input); err != nil { //nomutant:conditionals-negation both branches only log and return
			logger.Warn("Ignore message deserialize error while stream connection had not set")

			return
		}

		if outputMessage.MessageType == message.OutputStreamMessage { //nomutant:conditionals-negation both branches only log and return
			logger.Warn("Waiting for user to establish connection before processing incoming messages")

			return
		}

		logger.Warn("Received message while establishing connection", "messageType", outputMessage.MessageType)
	})

	logger.Debug("Connected to instance", "targetId", sess.GetTargetID(), "port", s.portParameters.PortNumber)

	return s, nil
}

// Name is the session name used inputStream the plugin.
func (s *PortSession) Name() string {
	return config.PortPluginName
}

// Stop terminates the port session and cleans up resources.
func (s *PortSession) Stop() error {
	if err := s.portSessionType.Stop(); err != nil {
		return fmt.Errorf("stopping port session: %w", err)
	}

	return nil
}

// SetSessionHandlers redirects inputStream/outputStream data to datachannel. Cancelling ctx
// ends the remote session and returns ctx.Err().
func (s *PortSession) SetSessionHandlers(ctx context.Context) error {
	return sessionutil.EndOnCancel(ctx, func() error {
		if err := s.portSessionType.InitializeStreams(ctx, s.session.GetAgentVersion()); err != nil {
			return fmt.Errorf("initializing streams: %w", err)
		}

		if err := s.portSessionType.ReadStream(ctx); err != nil {
			return fmt.Errorf("reading stream: %w", err)
		}

		return nil
	}, s.portSessionType.terminate)
}

// ProcessStreamMessagePayload writes messages received on datachannel to stdout.
func (s *PortSession) ProcessStreamMessagePayload(ctx context.Context, outputMessage message.ClientMessage) (bool, error) {
	if s.portSessionType.IsStreamNotSet() {
		s.logger.Debug("Waiting for streams to be established before processing incoming messages")

		return false, nil
	}

	s.logger.Log(ctx, log.LevelTrace, "Received payload from datachannel", "size", outputMessage.PayloadLength)

	if err := s.portSessionType.WriteStream(outputMessage); err != nil {
		return true, fmt.Errorf("writing stream: %w", err)
	}

	return true, nil
}
