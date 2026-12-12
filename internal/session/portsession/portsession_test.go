package portsession

import (
	"errors"
	"log/slog"
	"testing"

	"github.com/steveh/ecstoolkit/internal/jsonutil"
	"github.com/steveh/ecstoolkit/internal/message"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var errAcceptFailed = errors.New("accept failed")

func TestNewPortSessionRejectsOtherPortTypes(t *testing.T) {
	t.Parallel()

	sess := getSessionMock(t, getMockWsChannel())

	_, err := NewPortSession(slog.New(slog.DiscardHandler), sess, nil)

	require.ErrorIs(t, err, ErrUnsupportedPortType)
}

func TestInitializePortSessionForPortForwardingWithOldAgent(t *testing.T) {
	t.Parallel()

	var portParameters PortParameters

	if err := jsonutil.Remarshal(map[string]any{"portNumber": "8080", "type": LocalPortForwardingType}, &portParameters); err != nil {
		t.Errorf("Failed to remarshal properties: %v", err)

		return
	}

	mockLogger := slog.New(slog.DiscardHandler)

	mockWsChannel := getMockWsChannel()

	sess := getSessionMockWithParams(t, mockWsChannel, portParameters, "2.2.0.0")
	portSession, err := NewPortSession(mockLogger, sess, nil)
	require.NoError(t, err, "Initialize port session")

	mockWsChannel.AssertExpectations(t)
	assert.Equal(t, portParameters, portSession.portParameters, "Initialize port parameters")
	assert.IsType(t, &BasicPortForwarding{}, portSession.portSessionType)
}

func TestInitializePortSessionForPortForwarding(t *testing.T) {
	t.Parallel()

	var portParameters PortParameters

	if err := jsonutil.Remarshal(map[string]any{"portNumber": "8080", "type": LocalPortForwardingType}, &portParameters); err != nil {
		t.Errorf("Failed to remarshal properties: %v", err)

		return
	}

	mockLogger := slog.New(slog.DiscardHandler)

	mockWsChannel := getMockWsChannel()

	sess := getSessionMockWithParams(t, mockWsChannel, portParameters, "3.1.0.0")
	portSession, err := NewPortSession(mockLogger, sess, nil)
	require.NoError(t, err, "Initialize port session")

	mockWsChannel.AssertExpectations(t)
	assert.Equal(t, portParameters, portSession.portParameters, "Initialize port parameters")
	assert.IsType(t, &MuxPortForwarding{}, portSession.portSessionType)
}

// writeStub records WriteStream calls.
type writeStub struct {
	stubPortSession

	notSet   bool
	writeErr error
	written  []message.ClientMessage
}

func (s *writeStub) IsStreamNotSet() bool { return s.notSet }

func (s *writeStub) WriteStream(m message.ClientMessage) error {
	s.written = append(s.written, m)

	return s.writeErr
}

func TestProcessStreamMessagePayload(t *testing.T) {
	t.Parallel()

	payload := message.ClientMessage{Payload: []byte("from agent")}

	tests := []struct {
		name        string
		notSet      bool
		writeErr    error
		wantReady   bool
		wantWritten []message.ClientMessage
		wantErr     error
	}{
		{name: "waits until the stream is set", notSet: true},
		{name: "writes the payload to the stream", wantReady: true, wantWritten: []message.ClientMessage{payload}},
		{name: "returns the write error", writeErr: errWriteFailed, wantReady: true, wantWritten: []message.ClientMessage{payload}, wantErr: errWriteFailed},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			stub := &writeStub{notSet: tc.notSet, writeErr: tc.writeErr}
			s := &PortSession{portSessionType: stub, logger: slog.New(slog.DiscardHandler)}

			ready, err := s.ProcessStreamMessagePayload(t.Context(), payload)

			require.ErrorIs(t, err, tc.wantErr)
			assert.Equal(t, tc.wantReady, ready)
			assert.Equal(t, tc.wantWritten, stub.written)
		})
	}
}
