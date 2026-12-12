package portsession

import (
	"context"
	"errors"
	"log/slog"
	"testing"

	"github.com/steveh/ecstoolkit/internal/message"
	"github.com/steveh/ecstoolkit/internal/session"
	"github.com/stretchr/testify/require"
)

var (
	errSignals = errors.New("signals failed")
	errInit    = errors.New("init failed")
	errRead    = errors.New("read failed")
)

// versionOnlySession answers GetAgentVersion; SetSessionHandlers needs nothing else.
type versionOnlySession struct {
	session.ISessionTypeSupport
}

func (versionOnlySession) GetAgentVersion() string { return "3.0.0.0" }

// stubPortSession returns fixed errors from the calls SetSessionHandlers and Stop make.
type stubPortSession struct {
	signalsErr error
	initErr    error
	readErr    error
	stopErr    error
}

func (s stubPortSession) IsStreamNotSet() bool                            { return false }
func (s stubPortSession) HandleControlSignals(context.Context) error      { return s.signalsErr }
func (s stubPortSession) InitializeStreams(context.Context, string) error { return s.initErr }
func (s stubPortSession) ReadStream(context.Context) error                { return s.readErr }
func (s stubPortSession) WriteStream(message.ClientMessage) error         { return nil }
func (s stubPortSession) Stop() error                                     { return s.stopErr }

func TestSetSessionHandlersReturns(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		stub    stubPortSession
		wantErr error
	}{
		{name: "nil when signals and the stream both finish cleanly"},
		{name: "the control signal error", stub: stubPortSession{signalsErr: errSignals}, wantErr: errSignals},
		{name: "the stream initialisation error", stub: stubPortSession{initErr: errInit}, wantErr: errInit},
		{name: "the read error", stub: stubPortSession{readErr: errRead}, wantErr: errRead},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			portSession := PortSession{
				session:         versionOnlySession{},
				portSessionType: tc.stub,
				logger:          slog.New(slog.DiscardHandler),
			}

			err := portSession.SetSessionHandlers(context.Background())

			if tc.wantErr == nil {
				require.NoError(t, err)

				return
			}

			require.ErrorIs(t, err, tc.wantErr)
		})
	}
}
