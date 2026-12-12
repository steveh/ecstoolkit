package session

import (
	"context"

	"github.com/steveh/ecstoolkit/internal/message"
)

// ISessionPlugin defines the interface for session type implementations.
type ISessionPlugin interface {
	SetSessionHandlers(ctx context.Context) error
	ProcessStreamMessagePayload(ctx context.Context, streamDataMessage message.ClientMessage) (isHandlerReady bool, err error)
	Stop() error
	Name() string
}
