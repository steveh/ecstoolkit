// Package communicator implements a base communicator for network connections.
package communicator

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	"github.com/steveh/ecstoolkit/internal/config"
	"github.com/steveh/ecstoolkit/internal/websocketutil"
)

var (
	// ErrConnectionClosed is returned when the connection is closed.
	ErrConnectionClosed = fmt.Errorf("%w: connection closed", io.EOF)

	// ErrEmptyInput is returned when the input is empty.
	ErrEmptyInput = errors.New("input is empty")
)

// WebSocketChannel parent class for DataChannel.
type WebSocketChannel struct {
	channelURL   string
	isOpen       atomic.Bool // Use atomic.Bool instead of bool for thread safety
	writeLock    sync.Mutex
	connection   *websocket.Conn
	channelToken string
	signer       *Signer
	logger       *slog.Logger
}

// NewWebSocketChannel creates a WebSocketChannel. A nil signer dials unsigned.
func NewWebSocketChannel(channelURL string, channelToken string, signer *Signer, logger *slog.Logger) (*WebSocketChannel, error) {
	return &WebSocketChannel{
		channelToken: channelToken,
		channelURL:   channelURL,
		signer:       signer,
		logger:       logger.With("subsystem", "WebSocketChannel"),
	}, nil
}

// GetChannelToken gets the channel token.
func (c *WebSocketChannel) GetChannelToken() string {
	return c.channelToken
}

// SetChannelToken sets the channel token.
func (c *WebSocketChannel) SetChannelToken(channelToken string) {
	c.channelToken = channelToken
}

// SetStreamURL sets the stream url used the next time the channel is opened.
func (c *WebSocketChannel) SetStreamURL(channelURL string) {
	c.channelURL = channelURL
}

// GetStreamURL gets stream url.
func (c *WebSocketChannel) GetStreamURL() string {
	return c.channelURL
}

// SendMessage sends a byte message through the websocket connection.
// Examples of message type are websocket.TextMessage or websocket.Binary.
func (c *WebSocketChannel) SendMessage(input []byte, inputType int) error {
	if !c.isOpen.Load() {
		return ErrConnectionClosed
	}

	if len(input) < 1 {
		return ErrEmptyInput
	}

	c.writeLock.Lock()
	err := c.connection.WriteMessage(inputType, input)
	c.writeLock.Unlock()

	if err != nil {
		return fmt.Errorf("writing websocket message: %w", err)
	}

	return nil
}

// Close closes the corresponding connection.
func (c *WebSocketChannel) Close() error {
	c.logger.Debug("Closing", "url", c.channelURL)

	// Use CompareAndSwap to safely transition from open to closed state
	if c.isOpen.CompareAndSwap(true, false) {
		if err := websocketutil.NewWebsocketUtil(c.logger, nil).CloseConnection(c.connection); err != nil {
			return fmt.Errorf("closing websocket connection: %w", err)
		}

		return nil
	}

	c.logger.Warn("Connection already closed", "url", c.channelURL)

	return nil
}

// Open upgrades the http connection to a websocket connection.
func (c *WebSocketChannel) Open() error {
	// Retrieved on every open, so a reconnect signs with fresh credentials.
	header, err := c.signer.header(context.Background(), c.channelURL)
	if err != nil {
		return fmt.Errorf("signing websocket dial: %w", err)
	}

	ws, err := websocketutil.NewWebsocketUtil(c.logger, nil).OpenConnection(c.channelURL, header)
	if err != nil {
		return fmt.Errorf("opening websocket connection: %w", err)
	}

	c.connection = ws

	c.isOpen.Store(true)

	go func() {
		c.startPings(config.PingTimeInterval)
	}()

	return nil
}

// IsOpen checks if the channel is open.
func (c *WebSocketChannel) IsOpen() bool {
	return c.isOpen.Load()
}

// ReadMessage reads a message from the websocket connection.
func (c *WebSocketChannel) ReadMessage() ([]byte, error) {
	retryCount := 0

	for {
		if !c.isOpen.Load() {
			return nil, ErrConnectionClosed
		}

		messageType, rawMessage, err := c.connection.ReadMessage()

		switch {
		case err != nil:
			c.logger.Warn("Error receiving message", "retryCount", retryCount, "error", err.Error(), "messageType", messageType)

			retryCount++

			if retryCount >= config.RetryAttempt {
				return nil, fmt.Errorf("reached retry limit for receiving messages: %w", err)
			}
		case messageType != websocket.TextMessage && messageType != websocket.BinaryMessage:
			// We only accept text messages which are interpreted as UTF-8 or binary encoded text.
			return nil, fmt.Errorf("invalid message type: %w", err)
		default:
			return rawMessage, nil
		}
	}
}

// startPings starts the pinging process to keep the websocket channel alive.
func (c *WebSocketChannel) startPings(pingInterval time.Duration) {
	for {
		if !c.isOpen.Load() {
			c.logger.Debug("Connection closed, stopping pinging")

			return
		}

		if err := c.ping(); err != nil { //nomutant:conditionals-negation only chooses whether to log
			c.logger.Error("Error sending ping", "error", err)
		}

		time.Sleep(pingInterval)
	}
}

func (c *WebSocketChannel) ping() error {
	c.writeLock.Lock()
	defer c.writeLock.Unlock()

	c.logger.Debug("Sending ping")

	if err := c.connection.WriteMessage(websocket.PingMessage, []byte("keepalive")); err != nil {
		return fmt.Errorf("sending ping message: %w", err)
	}

	return nil
}
