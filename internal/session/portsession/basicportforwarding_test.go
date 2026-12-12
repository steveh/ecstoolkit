package portsession

import (
	"context"
	"log/slog"
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStartSessionTCPLocalPortFromDocument(t *testing.T) {
	t.Parallel()

	mockLogger := slog.New(slog.DiscardHandler)

	mockWsChannel := getMockWsChannel()

	sess := getSessionMock(t, mockWsChannel)

	portForwarding := NewBasicPortForwarding(sess, PortParameters{PortNumber: "22", Type: LocalPortForwardingType}, mockLogger)
	portForwarding.acceptConnection = func(_ net.Listener) (net.Conn, error) {
		return nil, errAcceptFailed
	}

	portSession := PortSession{
		session:         sess,
		portParameters:  PortParameters{PortNumber: "22", Type: LocalPortForwardingType, LocalPortNumber: "54321"},
		portSessionType: portForwarding,
		logger:          mockLogger,
	}
	if err := portSession.SetSessionHandlers(context.TODO()); err != nil {
		t.Logf("Error setting session handlers: %v", err)
	}

	assert.Equal(t, "54321", portSession.portParameters.LocalPortNumber)
}

func TestStartSessionTCPAcceptFailed(t *testing.T) {
	t.Parallel()

	mockLogger := slog.New(slog.DiscardHandler)
	mockWsChannel := getMockWsChannel()

	connErr := errAcceptFailed

	sess := getSessionMock(t, mockWsChannel)

	portForwarding := NewBasicPortForwarding(sess, PortParameters{PortNumber: "22", Type: LocalPortForwardingType}, mockLogger)
	portForwarding.acceptConnection = func(_ net.Listener) (net.Conn, error) {
		return nil, connErr
	}

	portSession := PortSession{
		session:         sess,
		portParameters:  PortParameters{PortNumber: "22", Type: LocalPortForwardingType},
		portSessionType: portForwarding,
		logger:          mockLogger,
	}
	require.ErrorIs(t, portSession.SetSessionHandlers(context.TODO()), connErr)
}

func TestStartSessionTCPConnectFailed(t *testing.T) {
	t.Parallel()

	mockLogger := slog.New(slog.DiscardHandler)
	mockWsChannel := getMockWsChannel()

	listenerError := ErrConnectionFailed

	sess := getSessionMock(t, mockWsChannel)

	portForwarding := NewBasicPortForwarding(sess, PortParameters{PortNumber: "22", Type: LocalPortForwardingType}, mockLogger)
	portForwarding.acceptConnection = func(_ net.Listener) (net.Conn, error) {
		return nil, listenerError
	}

	portSession := PortSession{
		session:         sess,
		portParameters:  PortParameters{PortNumber: "22", Type: LocalPortForwardingType},
		portSessionType: portForwarding,
		logger:          mockLogger,
	}
	require.ErrorIs(t, portSession.SetSessionHandlers(context.TODO()), listenerError)
}
