package datachannel

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"math/rand"
	"reflect"
	"sync/atomic"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/steveh/ecstoolkit/internal/communicator"
	"github.com/steveh/ecstoolkit/internal/config"
	"github.com/steveh/ecstoolkit/internal/encryption"
	"github.com/steveh/ecstoolkit/internal/message"
	"github.com/steveh/ecstoolkit/internal/retry"
	"github.com/steveh/ecstoolkit/internal/service"
	"github.com/steveh/ecstoolkit/internal/version"
	"github.com/steveh/ecstoolkit/log"
)

var (
	// ErrTimedOut is returned when the session times out.
	ErrTimedOut = errors.New("timed out")

	// ErrUnknownSessionType is returned when the session type is unknown.
	ErrUnknownSessionType = errors.New("unknown session type")

	// ErrUnsupportedAction is returned when the action is unsupported.
	ErrUnsupportedAction = errors.New("unsupported action")
)

// DataChannel used for communication between the mgs and the cli.
type DataChannel struct {
	wsChannel communicator.IWebSocketChannel
	role      string
	clientID  string
	sessionID string
	targetID  string
	// records sequence number of last acknowledged message received over data channel
	expectedSequenceNumber atomic.Int64
	// records sequence number of last stream data message sent over data channel
	streamDataSequenceNumber atomic.Int64
	// buffer to store outgoing stream messages until acknowledged
	// using linked list for this buffer as access to oldest message is required and it support faster deletion from any position of list
	outgoingMessageBuffer *ListMessageBuffer[StreamingMessage]
	// buffer to store incoming stream messages if received out of sequence
	// using map for this buffer as incoming messages can be out of order and retrieval would be faster by sequenceId
	incomingMessageBuffer *MapMessageBuffer[int64, StreamingMessage]
	// round trip time of latest acknowledged message
	roundTripTime float64
	// round trip time variation of latest acknowledged message
	roundTripTimeVariation float64
	// timeout used for resending unacknowledged message
	retransmissionTimeout time.Duration

	// Encrypter to encrypt/decrypt if agent requests encryption
	encryption        encryption.IEncrypter
	encryptionEnabled bool

	// SessionType
	sessionType       string
	isSessionTypeSet  chan bool
	sessionProperties any

	// Used to detect if resending a streaming message reaches timeout
	isStreamMessageResendTimeout chan bool

	// Handles data on output stream. Output stream is data outputted by the SSM agent and received here.
	outputStreamHandlers        []OutputStreamDataMessageHandler
	isSessionSpecificHandlerSet bool

	// AgentVersion received during handshake
	agentVersion string

	logger *slog.Logger

	displayMessages chan message.ClientMessage

	encryptorBuilder       EncryptorBuilder
	incomingMessageHandler IncomingMessageHandler
	stopHandler            StopHandler
}

// NewDataChannel creates a DataChannel.
func NewDataChannel(wsChannel communicator.IWebSocketChannel, encryptorBuilder EncryptorBuilder, clientID string, sessionID string, targetID string, logger *slog.Logger) (*DataChannel, error) {
	c := &DataChannel{
		wsChannel:                    wsChannel,
		encryptorBuilder:             encryptorBuilder,
		logger:                       logger.With("subsystem", "DataChannel"),
		role:                         config.RolePublishSubscribe,
		clientID:                     clientID,
		sessionID:                    sessionID,
		targetID:                     targetID,
		outgoingMessageBuffer:        NewListMessageBuffer[StreamingMessage](config.OutgoingMessageBufferCapacity),
		incomingMessageBuffer:        NewMapMessageBuffer[int64, StreamingMessage](config.IncomingMessageBufferCapacity),
		roundTripTime:                float64(config.DefaultRoundTripTime),
		roundTripTimeVariation:       config.DefaultRoundTripTimeVariation,
		retransmissionTimeout:        config.DefaultTransmissionTimeout,
		isSessionTypeSet:             make(chan bool, 1),
		isStreamMessageResendTimeout: make(chan bool, 1),
		displayMessages:              make(chan message.ClientMessage, 1),
	}

	c.RegisterIncomingMessageHandler(func(_ []byte) {})
	c.RegisterStopHandler(func() error { return nil })

	return c, nil
}

// GetDisplayMessages returns a channel for messages to be displayed.
func (c *DataChannel) GetDisplayMessages() <-chan message.ClientMessage {
	return c.displayMessages
}

// SendMessage sends a message to the service through datachannel.
func (c *DataChannel) SendMessage(input []byte, inputType int) error {
	err := c.wsChannel.SendMessage(input, inputType)
	if err != nil {
		return fmt.Errorf("sending message through data channel: %w", err)
	}

	return nil
}

// Open opens the data channel and registers the message handler.
func (c *DataChannel) Open(ctx context.Context, refreshTokenHandler RefreshTokenHandler, timeoutHandler TimeoutHandler) (string, error) {
	c.RegisterOutputStreamHandler(c.firstMessageHandler, false)

	openRetrier := retry.RepeatableExponentialRetryer{
		GeometricRatio: config.RetryBase,
		//nolint:gosec // retry jitter, not security
		InitialDelayInMilli: rand.Intn(config.DataChannelRetryInitialDelayMillis) + config.DataChannelRetryInitialDelayMillis, //nomutant:arithmetic-base only changes the retry delay
		MaxDelayInMilli:     config.DataChannelRetryMaxIntervalMillis,
		MaxAttempts:         config.DataChannelNumMaxRetries,
		CallableFunc: func() error {
			return c.reconnect()
		},
	}

	if err := c.open(); err != nil {
		c.logger.Warn("Error opening data channel, retrying", "sessionID", c.sessionID, "error", err)

		if err := openRetrier.Call(); err != nil {
			return "", fmt.Errorf("retrying open data channel: %w", err)
		}
	}

	go func() {
		// listen only returns once it fails, so err is never nil.
		if err := c.listen(ctx, refreshTokenHandler); !errors.Is(err, io.EOF) {
			c.logger.Error("Error listening to channel", "error", err)
		}
	}()

	// Scheduler for resending of data
	go func() {
		if err := c.resendStreamDataMessageScheduler(); err != nil {
			c.logger.Error("Error in stream data message resender", "error", err)

			c.isStreamMessageResendTimeout <- true
		}
	}()

	return c.establishSessionType(ctx, timeoutHandler)
}

// Close closes datachannel - its web socket connection.
func (c *DataChannel) Close() error {
	c.logger.Debug("Closing datachannel", "url", c.wsChannel.GetStreamURL())

	if err := c.wsChannel.Close(); err != nil {
		return fmt.Errorf("closing data channel: %w", err)
	}

	return nil
}

// SendFlag sends a data message with PayloadType as given flag.
func (c *DataChannel) SendFlag(ctx context.Context, flagType message.PayloadTypeFlag) error {
	flagBuf := new(bytes.Buffer)
	if err := binary.Write(flagBuf, binary.BigEndian, flagType); err != nil {
		return fmt.Errorf("writing flag to buffer: %w", err)
	}

	return c.SendInputDataMessage(ctx, message.Flag, flagBuf.Bytes())
}

// SendInputDataMessage sends a data message in a form of ClientMessage.
func (c *DataChannel) SendInputDataMessage(ctx context.Context, payloadType message.PayloadType, inputData []byte) error {
	var flag uint64

	var msg []byte

	var err error

	messageUUID := uuid.New()

	// today 'enter' is taken as 'next line' in winpty shell. so hardcoding 'next line' byte to actual 'enter' byte
	if bytes.Equal(inputData, []byte{10}) {
		inputData = []byte{13}
	}

	// Encrypt if encryption is enabled and payload type is Output
	if c.encryptionEnabled && payloadType == message.Output {
		inputData, err = c.encryption.Encrypt(inputData)
		if err != nil {
			return fmt.Errorf("encrypting input data: %w", err)
		}
	}

	sequenceNumber := c.streamDataSequenceNumber.Load()

	clientMessage := message.ClientMessage{
		MessageType:    message.InputStreamMessage,
		SchemaVersion:  1,
		CreatedDate:    uint64(time.Now().UnixMilli()),
		Flags:          flag,
		MessageID:      messageUUID,
		PayloadType:    uint32(payloadType),
		Payload:        inputData,
		SequenceNumber: sequenceNumber,
	}

	if msg, err = clientMessage.SerializeClientMessage(); err != nil {
		return fmt.Errorf("serializing client message: %w", err)
	}

	c.logger.Log(ctx, log.LevelTrace, "Sending message", "sequenceNumber", sequenceNumber)

	if err = c.SendMessage(msg, websocket.BinaryMessage); err != nil {
		return fmt.Errorf("sending message: %w", err)
	}

	streamingMessage := StreamingMessage{
		msg,
		sequenceNumber,
		time.Now(),
		0,
	}

	// Increment sequence number for next message
	c.streamDataSequenceNumber.Add(1)

	c.outgoingMessageBuffer.ForcePushBack(streamingMessage)

	return err
}

// RegisterOutputStreamHandler register a handler for messages of type OutputStream. This is usually called by the plugin.
func (c *DataChannel) RegisterOutputStreamHandler(handler OutputStreamDataMessageHandler, isSessionSpecificHandler bool) {
	c.isSessionSpecificHandlerSet = isSessionSpecificHandler
	c.outputStreamHandlers = append(c.outputStreamHandlers, handler)
}

// ProcessIncomingMessageBufferItems checks if new expected sequence stream data is present in incomingMessageBuffer.
// If so, processes it and increments the expected sequence number.
// Repeats until expected sequence stream data is not found in incomingMessageBuffer.
func (c *DataChannel) ProcessIncomingMessageBufferItems(ctx context.Context,
	outputMessage message.ClientMessage,
) error {
	for {
		// Check if there's a message with the expected sequence number
		expectedSeq := c.expectedSequenceNumber.Load()

		bufferedStreamMessage, exists := c.incomingMessageBuffer.Get(expectedSeq)
		if !exists || bufferedStreamMessage.Content == nil {
			// No more messages to process
			break
		}

		// Process the buffered message
		if err := c.processBufferedMessage(ctx, outputMessage, bufferedStreamMessage); err != nil {
			return fmt.Errorf("processing incoming message buffer items: %w", err)
		}
	}

	return nil
}

// ProcessKMSEncryptionHandshakeAction sets up the encrypter and calls KMS to generate a new data key. This is triggered
// when encryption is specified in HandshakeRequest.
func (c *DataChannel) ProcessKMSEncryptionHandshakeAction(ctx context.Context, actionParams json.RawMessage) error {
	kmsEncRequest := message.KMSEncryptionRequest{}
	if err := json.Unmarshal(actionParams, &kmsEncRequest); err != nil {
		return fmt.Errorf("failed to unmarshal KMS encryption request: %w", err)
	}

	c.logger.Debug("KMS encryption request", "request", kmsEncRequest)

	kmsKeyID := kmsEncRequest.KMSKeyID

	encryptor, err := c.encryptorBuilder.Build(ctx, kmsKeyID, c.sessionID, c.targetID)
	if err != nil {
		return fmt.Errorf("creating encryptor: %w", err)
	}

	c.encryption = encryptor

	return nil
}

// ProcessSessionTypeHandshakeAction processes session type action in HandshakeRequest. This sets the session type in the datachannel.
func (c *DataChannel) ProcessSessionTypeHandshakeAction(actionParams json.RawMessage) error {
	sessTypeReq := message.SessionTypeRequest{}
	if err := json.Unmarshal(actionParams, &sessTypeReq); err != nil {
		return fmt.Errorf("failed to unmarshal session type request: %w", err)
	}

	args := []any{
		"sessionType", sessTypeReq.SessionType,
	}

	props, ok := sessTypeReq.Properties.(map[string]any)
	if ok {
		for k, v := range props {
			args = append(args, k, v)
		}
	} else {
		args = append(args, "properties", sessTypeReq.Properties)
	}

	c.logger.Debug("Session type request", args...)

	switch sessTypeReq.SessionType {
	// This switch-case is just so that we can fail early if an unknown session type is passed in.
	case config.ShellPluginName, config.InteractiveCommandsPluginName, config.NonInteractiveCommandsPluginName:
		c.sessionType = config.ShellPluginName
		c.sessionProperties = sessTypeReq.Properties

		return nil
	case config.PortPluginName:
		c.sessionType = sessTypeReq.SessionType
		c.sessionProperties = sessTypeReq.Properties

		return nil
	default:
		return fmt.Errorf("%w: %s", ErrUnknownSessionType, sessTypeReq.SessionType)
	}
}

// GetSessionProperties returns SessionProperties of the DataChannel.
func (c *DataChannel) GetSessionProperties() any {
	return c.sessionProperties
}

// RegisterIncomingMessageHandler sets the message handler for the DataChannel.
func (c *DataChannel) RegisterIncomingMessageHandler(handler IncomingMessageHandler) {
	c.incomingMessageHandler = handler
}

// RegisterStopHandler sets the message handler for the DataChannel.
func (c *DataChannel) RegisterStopHandler(handler StopHandler) {
	c.stopHandler = handler
}

// GetAgentVersion returns agent version of the target instance.
func (c *DataChannel) GetAgentVersion() string {
	return c.agentVersion
}

// SetAgentVersion set agent version of the target instance.
func (c *DataChannel) SetAgentVersion(agentVersion string) {
	c.agentVersion = agentVersion
}

// GetExpectedSequenceNumber returns expected sequence number of the DataChannel.
func (c *DataChannel) GetExpectedSequenceNumber() int64 {
	return c.expectedSequenceNumber.Load()
}

// GetTargetID returns the channel target ID.
func (c *DataChannel) GetTargetID() string {
	return c.targetID
}

// listen reads messages until the websocket reaches EOF or fails beyond reconnecting.
//
//nomutant:all wiring only; the logic is in readLoop and reconnectWithToken.
func (c *DataChannel) listen(ctx context.Context, refreshTokenHandler RefreshTokenHandler) error {
	errorRetrier := retry.RepeatableExponentialRetryer{
		GeometricRatio:      config.RetryBase,
		InitialDelayInMilli: rand.Intn(config.DataChannelRetryInitialDelayMillis) + config.DataChannelRetryInitialDelayMillis, //nolint:gosec
		MaxDelayInMilli:     config.DataChannelRetryMaxIntervalMillis,
		MaxAttempts:         config.DataChannelNumMaxRetries,
		CallableFunc: func() error {
			return c.reconnectWithToken(ctx, refreshTokenHandler)
		},
	}

	return c.readLoop(ctx, errorRetrier.Call)
}

// reconnectWithToken reopens the data channel with a fresh token.
func (c *DataChannel) reconnectWithToken(ctx context.Context, refreshTokenHandler RefreshTokenHandler) error {
	token, streamURL, err := refreshTokenHandler(ctx)
	if err != nil {
		return fmt.Errorf("getting reconnection token: %w", err)
	}

	if token == "" {
		return ErrTimedOut
	}

	c.wsChannel.SetChannelToken(token)

	if streamURL != "" {
		c.wsChannel.SetStreamURL(streamURL)
	}

	if err := c.reconnect(); err != nil {
		return fmt.Errorf("reconnecting data channel: %w", err)
	}

	return nil
}

// readLoop hands each message to the handlers, and calls reconnect when a read fails.
func (c *DataChannel) readLoop(ctx context.Context, reconnect func() error) error {
	for {
		rawMessage, err := c.wsChannel.ReadMessage()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return err //nolint:wrapcheck
			}

			c.logger.Warn("Trying to reconnect session", "sequenceNumber", c.streamDataSequenceNumber.Load(), "error", err)

			if err := reconnect(); err != nil {
				c.logger.Warn("Reconnect error", "error", err)

				if closeErr := c.Close(); closeErr != nil { //nomutant:conditionals-negation only chooses whether to log
					c.logger.Error("Closing data channel failed", "error", closeErr)
				}

				return fmt.Errorf("reconnecting websocket channel: %w", err)
			}

			// The failed read returned no message to handle.
			continue
		}

		c.incomingMessageHandler(rawMessage)

		if err := c.outputMessageHandler(ctx, rawMessage); err != nil {
			if closeErr := c.Close(); closeErr != nil { //nomutant:conditionals-negation only chooses whether to log
				c.logger.Error("Closing data channel failed", "error", closeErr)
			}

			return err
		}
	}
}

// handleOutputMessage handles incoming stream data message by processing the payload and updating expectedSequenceNumber.
func (c *DataChannel) handleOutputMessage(
	ctx context.Context,
	outputMessage message.ClientMessage,
	rawMessage []byte,
) error {
	// Lock for reading expectedSequenceNumber
	expectedSeq := c.expectedSequenceNumber.Load()

	// Handle unexpected sequence messages first
	if outputMessage.SequenceNumber != expectedSeq {
		return c.handleUnexpectedSequenceMessage(ctx, outputMessage, rawMessage)
	}

	var err error

	// Process the message based on its payload type
	//nolint:exhaustive
	switch message.PayloadType(outputMessage.PayloadType) {
	case message.HandshakeRequestPayloadType:
		err = c.handleHandshakeRequestOutputMessage(ctx, outputMessage)
	case message.HandshakeCompletePayloadType:
		err = c.handleHandshakeCompleteOutputMessage(ctx, outputMessage)
	case message.EncChallengeRequest:
		err = c.handleEncryptionChallengeRequestOutputMessage(ctx, outputMessage)
	default:
		err = c.handleDefaultOutputMessage(ctx, outputMessage)
	}

	if err != nil {
		return err
	}

	// Increment the expected sequence number after successful processing
	c.expectedSequenceNumber.Add(1)

	// Process any buffered messages that are now in sequence
	return c.ProcessIncomingMessageBufferItems(ctx, outputMessage)
}

// handleAcknowledgeMessage deserializes acknowledge content and processes it.
func (c *DataChannel) handleAcknowledgeMessage(
	outputMessage message.ClientMessage,
) error {
	acknowledgeMessage, err := outputMessage.DeserializeDataStreamAcknowledgeContent()
	if err != nil {
		return fmt.Errorf("deserializing data stream acknowledge content: %w", err)
	}

	c.processAcknowledgedMessage(acknowledgeMessage)

	return nil
}

// handleChannelClosedMessage handles the channel closed message and exits the shell.
func (c *DataChannel) handleChannelClosedMessage(outputMessage message.ClientMessage) error {
	channelClosedMessage, err := outputMessage.DeserializeChannelClosedMessage()
	if err != nil {
		return fmt.Errorf("deserializing channel closed message: %w", err)
	}

	c.logger.Debug("Session message", "sessionID", c.sessionID, "output", channelClosedMessage.Output)

	if err := c.stopHandler(); err != nil {
		return fmt.Errorf("calling stop handler: %w", err)
	}

	return nil
}

// establishSessionType establishes the session type for the DataChannel.
func (c *DataChannel) establishSessionType(ctx context.Context, timeoutHandler TimeoutHandler) (string, error) {
	select {
	case <-c.isStreamMessageResendTimeout:
		c.logger.Warn("Stream data timeout", "sessionID", c.sessionID)

		if err := timeoutHandler(ctx); err != nil {
			return "", fmt.Errorf("calling timeout handler: %w", err)
		}

		return "", fmt.Errorf("%w: timeout", ErrUnknownSessionType)
	case set := <-c.isSessionTypeSet:
		c.logger.Debug("Session type set", "sessionType", c.sessionType)

		// The session type is set either by handshake or the first packet received.
		if !set {
			return "", fmt.Errorf("%w: session type not set", ErrUnknownSessionType)
		}

		return c.sessionType, nil
	}
}

// reconnect calls ResumeSession API to reconnect datachannel when connection is lost.
func (c *DataChannel) reconnect() error {
	var err error
	if err = c.Close(); err != nil { //nomutant:conditionals-negation only chooses whether to log
		c.logger.Warn("Closing datachannel failed", "error", err)
	}

	if err = c.open(); err != nil {
		return fmt.Errorf("reconnecting data channel %s: %w", c.wsChannel.GetStreamURL(), err)
	}

	c.logger.Debug("Successfully reconnected to data channel", "url", c.wsChannel.GetStreamURL())

	return nil
}

// open opens websocket connects and does final handshake to acknowledge connection.
func (c *DataChannel) open() error {
	if err := c.wsChannel.Open(); err != nil {
		return fmt.Errorf("opening data channel: %w", err)
	}

	if err := c.finalizeDataChannelHandshake(c.wsChannel.GetChannelToken()); err != nil {
		return fmt.Errorf("error sending token for handshake: %w", err)
	}

	return nil
}

func (c *DataChannel) firstMessageHandler(ctx context.Context, outputMessage message.ClientMessage) (bool, error) {
	// Immediately deregister self so that this handler is only called once, for the first message
	c.deregisterOutputStreamHandler(c.firstMessageHandler)

	// Only set session type if the session type has not already been set. Usually session type will be set
	// by handshake protocol which would be the first message but older agents may not perform handshake
	if c.sessionType == "" {
		if outputMessage.PayloadType == uint32(message.Output) {
			c.logger.Warn("Setting session type to shell based on PayloadType!")

			c.sessionType = config.ShellPluginName
			c.isSessionTypeSet <- true

			c.displayMessages <- outputMessage
		}
	}

	return true, nil
}

// resendStreamDataMessageScheduler spawns a separate go thread which keeps checking outgoingMessageBuffer at fixed interval
// and resends first message if time elapsed since lastSentTime of the message is more than acknowledge wait time.
//
//nomutant:all wiring only; the resend logic is in resendOldestMessage.
func (c *DataChannel) resendStreamDataMessageScheduler() error {
	for {
		time.Sleep(config.ResendSleepInterval)

		if err := c.resendOldestMessage(time.Now()); err != nil {
			return err
		}
	}
}

// resendOldestMessage resends the oldest unacknowledged message if its retransmission timeout has passed at now.
// It returns ErrTimedOut once the message has been resent config.ResendMaxAttempt times.
func (c *DataChannel) resendOldestMessage(now time.Time) error {
	streamMessage, exists := c.outgoingMessageBuffer.Front()
	if !exists || now.Sub(streamMessage.LastSentTime) <= c.retransmissionTimeout {
		return nil
	}

	c.logger.Debug("Resend stream data message", "sequenceNumber", streamMessage.SequenceNumber, "attempt", streamMessage.ResendAttempt)

	if streamMessage.ResendAttempt >= config.ResendMaxAttempt {
		c.logger.Warn("Message resent too many times", "sequenceNumber", streamMessage.SequenceNumber, "maxAttempts", config.ResendMaxAttempt)

		return ErrTimedOut
	}

	streamMessage.ResendAttempt++
	if err := c.SendMessage(streamMessage.Content, websocket.BinaryMessage); err != nil { //nomutant:conditionals-negation only chooses whether to log
		c.logger.Warn("Unable to send stream data message", "error", err)
	}

	streamMessage.LastSentTime = now

	// Front returns a copy, so write the update back unless the message was acknowledged meanwhile.
	c.outgoingMessageBuffer.replaceIf(func(m StreamingMessage) bool {
		return m.SequenceNumber == streamMessage.SequenceNumber
	}, streamMessage)

	return nil
}

// deregisterOutputStreamHandler deregisters a handler previously registered using RegisterOutputStreamHandler.
func (c *DataChannel) deregisterOutputStreamHandler(handler OutputStreamDataMessageHandler) {
	// Find and remove "handler"
	for i, v := range c.outputStreamHandlers {
		if reflect.ValueOf(v).Pointer() == reflect.ValueOf(handler).Pointer() {
			c.outputStreamHandlers = append(c.outputStreamHandlers[:i], c.outputStreamHandlers[i+1:]...)

			break
		}
	}
}

// finalizeDataChannelHandshake sends the token for service to acknowledge the connection.
func (c *DataChannel) finalizeDataChannelHandshake(tokenValue string) error {
	uid := uuid.New().String()

	c.logger.Debug("Sending token through data channel to acknowledge connection", "url", c.wsChannel.GetStreamURL())
	openDataChannelInput := service.OpenDataChannelInput{
		MessageSchemaVersion: aws.String(config.MessageSchemaVersion),
		RequestID:            aws.String(uid),
		TokenValue:           aws.String(tokenValue),
		ClientID:             aws.String(c.clientID),
		ClientVersion:        aws.String(version.Version),
	}

	openDataChannelInputBytes, err := json.Marshal(openDataChannelInput)
	if err != nil {
		return fmt.Errorf("serializing open data channel input: %w", err)
	}

	return c.SendMessage(openDataChannelInputBytes, websocket.TextMessage)
}

// processAcknowledgedMessage processes acknowledge messages by deleting them from outgoingMessageBuffer.
func (c *DataChannel) processAcknowledgedMessage(acknowledgeMessageContent message.AcknowledgeContent) {
	acknowledgeSequenceNumber := acknowledgeMessageContent.SequenceNumber

	removedMessage, removed := c.outgoingMessageBuffer.RemoveIf(func(msg StreamingMessage) bool {
		return msg.SequenceNumber == acknowledgeSequenceNumber
	})

	if removed {
		// Calculate retransmission timeout based on latest round trip time of the removed message
		c.calculateRetransmissionTimeout(removedMessage)
	} else {
		c.logger.Debug("Received ack for message not found in buffer or already acknowledged", "sequenceNumber", acknowledgeSequenceNumber)
	}
}

// sendAcknowledgeMessage sends acknowledge message for stream data over data channel.
func (c *DataChannel) sendAcknowledgeMessage(ctx context.Context, streamDataMessage message.ClientMessage) error {
	dataStreamAcknowledgeContent := message.AcknowledgeContent{
		MessageType:         streamDataMessage.MessageType,
		MessageID:           streamDataMessage.MessageID.String(),
		SequenceNumber:      streamDataMessage.SequenceNumber,
		IsSequentialMessage: true,
	}

	msg, err := message.SerializeClientMessageWithAcknowledgeContent(dataStreamAcknowledgeContent)
	if err != nil {
		return fmt.Errorf("serializing acknowledge message: %w", err)
	}

	if err := c.SendMessage(msg, websocket.BinaryMessage); err != nil {
		return fmt.Errorf("sending acknowledge message: %w", err)
	}

	c.logger.Log(ctx, log.LevelTrace, "Sent acknowledge message", "sequenceNumber", streamDataMessage.SequenceNumber)

	return nil
}

// calculateRetransmissionTimeout calculates message retransmission timeout value based on round trip time on given message.
func (c *DataChannel) calculateRetransmissionTimeout(streamingMessage RoundTripTiming) {
	newRoundTripTime := float64(streamingMessage.GetRoundTripTime())

	c.roundTripTimeVariation = ((1 - config.RTTVConstant) * c.roundTripTimeVariation) +
		(config.RTTVConstant * math.Abs(c.roundTripTime-newRoundTripTime))

	c.roundTripTime = ((1 - config.RTTConstant) * c.roundTripTime) +
		(config.RTTConstant * newRoundTripTime)

	c.retransmissionTimeout = min(time.Duration(c.roundTripTime+
		math.Max(float64(config.ClockGranularity), float64(4*c.roundTripTimeVariation))), //nolint:mnd
		config.MaxTransmissionTimeout)
}

// outputMessageHandler gets output on the data channel.
func (c *DataChannel) outputMessageHandler(ctx context.Context, rawMessage []byte) error {
	var outputMessage message.ClientMessage
	if err := outputMessage.DeserializeClientMessage(rawMessage); err != nil {
		return fmt.Errorf("could not deserialize rawMessage: %w: '%s'", err, rawMessage)
	}

	if err := outputMessage.Validate(); err != nil {
		return fmt.Errorf("validating output message: %w", err)
	}

	c.logger.Log(ctx, log.LevelTrace, "Processing stream data message", "type", outputMessage.MessageType)

	switch outputMessage.MessageType {
	case message.OutputStreamMessage:
		return c.handleOutputMessage(ctx, outputMessage, rawMessage)
	case message.AcknowledgeMessage:
		return c.handleAcknowledgeMessage(outputMessage)
	case message.ChannelClosedMessage:
		return c.handleChannelClosedMessage(outputMessage)
	case message.StartPublicationMessage, message.PausePublicationMessage:
		return nil
	default:
		c.logger.Warn("Invalid message type received", "messageType", outputMessage.MessageType)
	}

	return nil
}

// handleHandshakeRequest is the handler for payloads of type HandshakeRequest.
func (c *DataChannel) handleHandshakeRequest(ctx context.Context, clientMessage message.ClientMessage) error {
	handshakeRequest, err := clientMessage.DeserializeHandshakeRequest()
	if err != nil {
		return fmt.Errorf("deserializing handshake request: %w", err)
	}

	c.agentVersion = handshakeRequest.AgentVersion

	var errorList []error

	var handshakeResponse message.HandshakeResponsePayload

	handshakeResponse.ClientVersion = version.Version
	handshakeResponse.ProcessedClientActions = []message.ProcessedClientAction{}

	c.logger.Debug("Handshake request", "agentVersion", handshakeRequest.AgentVersion)

	for _, action := range handshakeRequest.RequestedClientActions {
		var processedAction message.ProcessedClientAction

		switch action.ActionType {
		case message.KMSEncryption:
			c.logger.Debug("Processing KMS encryption action", "actionType", action.ActionType)

			processedAction.ActionType = action.ActionType

			err := c.ProcessKMSEncryptionHandshakeAction(ctx, action.ActionParameters)
			if err != nil {
				processedAction.ActionStatus = message.Failed
				processedAction.Error = fmt.Sprintf("processing action %s: %s", message.KMSEncryption, err)
				errorList = append(errorList, err)
			} else {
				processedAction.ActionStatus = message.Success
				processedAction.ActionResult = message.KMSEncryptionResponse{
					KMSCipherTextKey: c.encryption.GetEncryptedDataKey(),
				}
				c.encryptionEnabled = true
			}
		case message.SessionType:
			c.logger.Debug("Processing session type action", "actionType", action.ActionType)

			processedAction.ActionType = action.ActionType

			err := c.ProcessSessionTypeHandshakeAction(action.ActionParameters)
			if err != nil {
				processedAction.ActionStatus = message.Failed
				processedAction.Error = fmt.Sprintf("processing action %s: %s",
					message.SessionType, err)

				errorList = append(errorList, err)
			} else {
				processedAction.ActionStatus = message.Success
			}

		default:
			c.logger.Debug("Processing unsupported action", "actionType", action.ActionType)

			err = fmt.Errorf("%w: %s", ErrUnsupportedAction, action.ActionType)
			processedAction.ActionType = action.ActionType
			processedAction.ActionResult = message.Unsupported
			processedAction.Error = err.Error()
			errorList = append(errorList, err)
		}

		handshakeResponse.ProcessedClientActions = append(handshakeResponse.ProcessedClientActions, processedAction)
	}

	for _, x := range errorList {
		handshakeResponse.Errors = append(handshakeResponse.Errors, x.Error())
	}

	return c.sendHandshakeResponse(ctx, handshakeResponse)
}

// handleHandshakeComplete is the handler for when the payload type is HandshakeComplete. This will trigger
// the plugin to start.
func (c *DataChannel) handleHandshakeComplete(clientMessage message.ClientMessage) error {
	handshakeComplete, err := clientMessage.DeserializeHandshakeComplete()
	if err != nil {
		return fmt.Errorf("handling handshake complete: %w", err)
	}

	// SessionType would be set when handshake request is received
	if c.sessionType != "" {
		c.isSessionTypeSet <- true
	} else {
		c.isSessionTypeSet <- false
	}

	c.logger.Debug("Handshake Complete", "sessionType", c.sessionType, "timeToComplete", handshakeComplete.HandshakeTimeToComplete, "message", handshakeComplete.CustomerMessage)

	return nil
}

// handleEncryptionChallengeRequest receives EncryptionChallenge and responds.
func (c *DataChannel) handleEncryptionChallengeRequest(ctx context.Context, clientMessage message.ClientMessage) error {
	var err error

	var encChallengeReq message.EncryptionChallengeRequest

	err = json.Unmarshal(clientMessage.Payload, &encChallengeReq)
	if err != nil {
		return fmt.Errorf("could not deserialize rawMessage, %s : %w", clientMessage.Payload, err)
	}

	challenge := encChallengeReq.Challenge

	challenge, err = c.encryption.Decrypt(challenge)
	if err != nil {
		return fmt.Errorf("decrypting challenge: %w", err)
	}

	challenge, err = c.encryption.Encrypt(challenge)
	if err != nil {
		return fmt.Errorf("encrypting challenge: %w", err)
	}

	encChallengeResp := message.EncryptionChallengeResponse{
		Challenge: challenge,
	}

	err = c.sendEncryptionChallengeResponse(ctx, encChallengeResp)

	return err
}

// sendEncryptionChallengeResponse sends EncryptionChallengeResponse.
func (c *DataChannel) sendEncryptionChallengeResponse(ctx context.Context, response message.EncryptionChallengeResponse) error {
	resultBytes, err := json.Marshal(response)
	if err != nil {
		return fmt.Errorf("could not serialize EncChallengeResponse message: %v, err: %w", response, err)
	}

	c.logger.Log(ctx, log.LevelTrace, "Sending EncChallengeResponse message")

	if err := c.SendInputDataMessage(ctx, message.EncChallengeResponse, resultBytes); err != nil {
		return err
	}

	return nil
}

// sendHandshakeResponse sends HandshakeResponse.
func (c *DataChannel) sendHandshakeResponse(ctx context.Context, response message.HandshakeResponsePayload) error {
	resultBytes, err := json.Marshal(response)
	if err != nil {
		return fmt.Errorf("serializing HandshakeResponse message: %v, err: %w", response, err)
	}

	c.logger.Log(ctx, log.LevelTrace, "Sending HandshakeResponse message")

	return c.SendInputDataMessage(ctx, message.HandshakeResponsePayloadType, resultBytes)
}

func (c *DataChannel) processOutputMessageWithHandlers(ctx context.Context, message message.ClientMessage) (bool, error) {
	// Return false if sessionType is known but session specific handler is not set
	if c.sessionType != "" && !c.isSessionSpecificHandlerSet {
		return false, nil
	}

	var isHandlerReady bool

	var err error

	for _, handler := range c.outputStreamHandlers {
		isHandlerReady, err = handler(ctx, message)
		// Break the processing of message and return if session specific handler is not ready
		if err != nil || !isHandlerReady {
			break
		}
	}

	return isHandlerReady, err
}

// handleHandshakeRequestOutputMessage handles output messages of type HandshakeRequestPayloadType.
func (c *DataChannel) handleHandshakeRequestOutputMessage(ctx context.Context, outputMessage message.ClientMessage) error {
	if err := c.sendAcknowledgeMessage(ctx, outputMessage); err != nil {
		return err
	}

	c.logger.Log(ctx, log.LevelTrace, "Processing HandshakeRequest message",
		"type", outputMessage.MessageType,
		"sequenceNumber", outputMessage.SequenceNumber,
		"createdDate", outputMessage.CreatedDate,
		"id", outputMessage.MessageID,
		"flags", outputMessage.Flags,
		"payloadType", outputMessage.PayloadType,
		"payload", hex.EncodeToString(outputMessage.Payload))

	if err := c.handleHandshakeRequest(ctx, outputMessage); err != nil {
		return fmt.Errorf("handling handshake request output message: %w", err)
	}

	return nil
}

// handleHandshakeCompleteOutputMessage handles output messages of type HandshakeCompletePayloadType.
func (c *DataChannel) handleHandshakeCompleteOutputMessage(ctx context.Context, outputMessage message.ClientMessage) error {
	if err := c.sendAcknowledgeMessage(ctx, outputMessage); err != nil {
		return err
	}

	if err := c.handleHandshakeComplete(outputMessage); err != nil {
		return fmt.Errorf("handling handshake complete output message: %w", err)
	}

	return nil
}

// handleEncryptionChallengeRequestOutputMessage handles output messages of type EncChallengeRequest.
func (c *DataChannel) handleEncryptionChallengeRequestOutputMessage(ctx context.Context, outputMessage message.ClientMessage) error {
	if err := c.sendAcknowledgeMessage(ctx, outputMessage); err != nil {
		return err
	}

	if err := c.handleEncryptionChallengeRequest(ctx, outputMessage); err != nil {
		return fmt.Errorf("handling encryption challenge request output message: %w", err)
	}

	return nil
}

// handleDefaultOutputMessage handles output messages of any other type.
func (c *DataChannel) handleDefaultOutputMessage(ctx context.Context, outputMessage message.ClientMessage) error {
	c.logger.Log(ctx, log.LevelTrace, "Processing incoming stream data message", "sequenceNumber", outputMessage.SequenceNumber)

	payload, err := c.decryptOutput(outputMessage)
	if err != nil {
		return fmt.Errorf("decrypting incoming data payload: %w", err)
	}

	outputMessage.Payload = payload

	isHandlerReady, err := c.processOutputMessageWithHandlers(ctx, outputMessage)
	if err != nil {
		return fmt.Errorf("handling default output message: %w", err)
	}

	if !isHandlerReady {
		c.logger.Warn("Stream data message not processed", "sequenceNumber", outputMessage.SequenceNumber, "reason", "session handler not ready")

		return nil
	}

	// Acknowledge outputMessage only if session specific handler is ready
	return c.sendAcknowledgeMessage(ctx, outputMessage)
}

// decryptOutput returns the message payload, decrypted if encryption is enabled and it is output, standard error or an exit code.
func (c *DataChannel) decryptOutput(outputMessage message.ClientMessage) ([]byte, error) {
	if c.encryptionEnabled &&
		(outputMessage.PayloadType == uint32(message.Output) ||
			outputMessage.PayloadType == uint32(message.StdErr) ||
			outputMessage.PayloadType == uint32(message.ExitCode)) {
		return c.encryption.Decrypt(outputMessage.Payload) //nolint:wrapcheck // callers wrap
	}

	return outputMessage.Payload, nil
}

// handleUnexpectedSequenceMessage handles messages with unexpected sequence numbers.
func (c *DataChannel) handleUnexpectedSequenceMessage(ctx context.Context, outputMessage message.ClientMessage, rawMessage []byte) error {
	expectedSeq := c.expectedSequenceNumber.Load()

	c.logger.Debug("Unexpected sequence message received", "receivedSequence", outputMessage.SequenceNumber, "expectedSequence", expectedSeq)

	// If incoming message sequence number is greater then expected sequence number and incomingMessageBuffer has capacity,
	// add message to incomingMessageBuffer and send acknowledgement
	if outputMessage.SequenceNumber > expectedSeq { //nomutant:conditionals-boundary the only caller passes sequence numbers other than the expected one
		c.logger.Debug("Received sequence number is higher than expected", "receivedSequence", outputMessage.SequenceNumber, "expectedSequence", expectedSeq)

		if !c.incomingMessageBuffer.IsFull() {
			if err := c.sendAcknowledgeMessage(ctx, outputMessage); err != nil {
				return err
			}

			streamingMessage := StreamingMessage{
				rawMessage,
				outputMessage.SequenceNumber,
				time.Now(),
				0,
			}

			_ = c.incomingMessageBuffer.SetUnlessFull(streamingMessage.SequenceNumber, streamingMessage)
		}
	}

	return nil
}

// processBufferedMessage processes a single buffered message and updates the expected sequence number.
func (c *DataChannel) processBufferedMessage(ctx context.Context, outputMessage message.ClientMessage, bufferedStreamMessage StreamingMessage) error {
	c.logger.Log(ctx, log.LevelTrace, "Processing stream data message from incomingMessageBuffer", "sequenceNumber", bufferedStreamMessage.SequenceNumber)

	if err := outputMessage.DeserializeClientMessage(bufferedStreamMessage.Content); err != nil {
		return fmt.Errorf("deserializing raw message: %w", err)
	}

	payload, err := c.decryptOutput(outputMessage)
	if err != nil {
		return fmt.Errorf("decrypting buffered message data payload: %w", err)
	}

	outputMessage.Payload = payload

	if _, err := c.processOutputMessageWithHandlers(ctx, outputMessage); err != nil {
		return fmt.Errorf("processing output message with handlers: %w", err)
	}

	c.expectedSequenceNumber.Add(1)

	_, _ = c.incomingMessageBuffer.Remove(bufferedStreamMessage.SequenceNumber)

	return nil
}
