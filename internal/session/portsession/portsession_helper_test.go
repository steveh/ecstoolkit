package portsession

import (
	"encoding/json"
	"io"
	"log/slog"
	"testing"

	"github.com/steveh/ecstoolkit/internal/communicator"
	"github.com/steveh/ecstoolkit/internal/communicator/mocks"
	"github.com/steveh/ecstoolkit/internal/config"
	"github.com/steveh/ecstoolkit/internal/datachannel"
	encryptionmocks "github.com/steveh/ecstoolkit/internal/encryption/mocks"
	"github.com/steveh/ecstoolkit/internal/message"
	"github.com/steveh/ecstoolkit/internal/session"
	"github.com/stretchr/testify/require"
)

const (
	agentVersion = "2.3.750.0"
)

func getMockWsChannel() *mocks.IWebSocketChannel {
	return &mocks.IWebSocketChannel{}
}

func getMockOutputMessage() message.ClientMessage {
	return message.ClientMessage{
		PayloadType:   uint32(message.Output),
		Payload:       []byte("testing123"),
		PayloadLength: 10,
	}
}

func getMockProperties() map[string]any {
	return map[string]any{
		"PortNumber": "22",
	}
}

func getSessionMock(t *testing.T, wsChannel communicator.IWebSocketChannel) *session.Session {
	t.Helper()

	return getSessionMockWithParams(t, wsChannel, getMockProperties(), agentVersion)
}

func getSessionMockWithParams(t *testing.T, wsChannel communicator.IWebSocketChannel, properties any, agentVersion string) *session.Session {
	t.Helper()

	mockLogger := slog.New(slog.DiscardHandler)
	mockEncryptorBuilder := encryptionmocks.NewMockEncryptorBuilder(nil)

	dataChannel, err := datachannel.NewDataChannel(wsChannel, mockEncryptorBuilder, "clientId", "sessionId", "targetId", mockLogger)
	require.NoError(t, err)

	dataChannel.SetAgentVersion(agentVersion)

	actionParams := message.SessionTypeRequest{
		SessionType: config.PortPluginName,
		Properties:  properties,
	}
	b, err := json.Marshal(actionParams)
	require.NoError(t, err)
	err = dataChannel.ProcessSessionTypeHandshakeAction(b)
	require.NoError(t, err)

	mockSession, err := session.NewSession(nil, dataChannel, "", mockLogger, io.Discard)
	require.NoError(t, err)

	return mockSession
}
