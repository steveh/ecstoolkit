package session

import (
	"context"

	"github.com/steveh/ecstoolkit/internal/message"
)

// ISessionSubTypeSupport defines the interface for session plugin support operations.
type ISessionSubTypeSupport interface {
	SendFlag(ctx context.Context, flagType message.PayloadTypeFlag) error
	SendInputDataMessage(ctx context.Context, payloadType message.PayloadType, inputData []byte) error
	GetAgentVersion() string
	TerminateSession(ctx context.Context) error
	GetTargetID() string
	GetSessionID() string
}
