// Package shellsession starts shell session.
package shellsession

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"time"

	"github.com/steveh/ecstoolkit/internal/config"
	"github.com/steveh/ecstoolkit/internal/message"
	"github.com/steveh/ecstoolkit/internal/session"
	"github.com/steveh/ecstoolkit/internal/session/sessionutil"
	"github.com/steveh/ecstoolkit/internal/util"
	"golang.org/x/sync/errgroup"
	"golang.org/x/term"
)

const (
	// ResizeSleepInterval defines the interval between terminal size checks.
	ResizeSleepInterval = time.Millisecond * 500 //nomutant:arithmetic-base constant, evaluated at compile time so coverage never reaches this line

	// StdinBufferLimit defines the maximum size of the standard input buffer.
	StdinBufferLimit = 1024
)

// ErrZeroWidthOrHeight is returned when the terminal width or height is zero.
var ErrZeroWidthOrHeight = errors.New("terminal width or height is zero")

// ShellSession represents a shell session that handles terminal interactions.
type ShellSession struct {
	session session.ISessionTypeSupport

	// SizeData is used to store size data at session level to compare with new size.
	SizeData      message.SizeData
	shutdown      context.CancelFunc
	logger        *slog.Logger
	terminalSizer TerminalSizer
	terminate     func(context.Context) error
	escape        escapeFilter
	out           io.Writer
}

var _ session.ISessionPlugin = (*ShellSession)(nil)

// TerminalSizer is a function type that retrieves the size of the terminal.
type TerminalSizer = func(fd int) (width, height int, err error)

// NewShellSession creates a new shell session.
func NewShellSession(logger *slog.Logger, sess session.ISessionSupport) (*ShellSession, error) {
	s := &ShellSession{
		session:       sess,
		logger:        logger.With("subsystem", "ShellSession"),
		terminalSizer: term.GetSize,
		terminate:     sess.TerminateSession,
		out:           os.Stdout,
	}

	logger.Debug("Using shell session")

	sess.RegisterOutputStreamHandler(s.ProcessStreamMessagePayload, true)

	sess.RegisterStopHandler(s.Stop)

	sess.RegisterIncomingMessageHandler(func(_ []byte) {})

	return s, nil
}

// Name is the session name used in the plugin.
func (s *ShellSession) Name() string {
	return config.ShellPluginName
}

// SetSessionHandlers sets up handlers for terminal input, resizing, and control signals.
//
//nomutant:all wiring only; the restore error handling is in withRestoreError.
func (s *ShellSession) SetSessionHandlers(ctx context.Context) (err error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	s.shutdown = cancel

	fd := int(os.Stdin.Fd())

	oldState, err := term.GetState(fd)
	if err != nil {
		return fmt.Errorf("getting terminal state: %w", err)
	}

	defer func() {
		if oldState != nil {
			err = s.withRestoreError(err, term.Restore(fd, oldState))
		}
	}()

	eg, ctx := errgroup.WithContext(ctx)

	// handle re-size
	eg.Go(func() error {
		return s.handleTerminalResize(ctx)
	})

	// handle control signals
	eg.Go(func() error {
		return s.HandleControlSignals(ctx)
	})

	// handles keyboard input
	eg.Go(func() error {
		return s.handleKeyboardInput(ctx)
	})

	if _, err := term.MakeRaw(fd); err != nil {
		return fmt.Errorf("setting terminal to raw mode: %w", err)
	}

	if err := eg.Wait(); err != nil {
		return fmt.Errorf("waiting for goroutine group: %w", err)
	}

	return nil
}

// ProcessStreamMessagePayload prints payload received on datachannel to console.
func (s *ShellSession) ProcessStreamMessagePayload(ctx context.Context, outputMessage message.ClientMessage) (bool, error) {
	s.session.DisplayMessage(outputMessage)

	return true, nil
}

// Stop restores the terminal settings and exits.
func (s *ShellSession) Stop() error {
	// Must be closed to avoid errors.
	if err := s.session.Close(); err != nil {
		return fmt.Errorf("closing DataChannel: %w", err)
	}

	s.shutdown()

	return nil
}

// HandleControlSignals handles control signals when given by user.
//
//nomutant:all wiring only; the response to a signal is in forwardSignal.
func (s *ShellSession) HandleControlSignals(ctx context.Context) error {
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, sessionutil.ControlSignals...)

	for {
		select {
		case <-ctx.Done():
			return nil
		case sig := <-signals:
			if err := s.forwardSignal(ctx, sig); err != nil {
				return err
			}
		}
	}
}

// withRestoreError returns err, or the restore error when err is nil.
// A restore error that would hide err is logged instead.
func (s *ShellSession) withRestoreError(err, restoreErr error) error {
	if restoreErr == nil {
		return err
	}

	if err == nil {
		return fmt.Errorf("restoring terminal state: %w", restoreErr)
	}

	s.logger.Error("Error restoring terminal state", "error", restoreErr)

	return err
}

// forwardSignal sends the terminal byte for a control signal to the agent, and ignores other signals.
func (s *ShellSession) forwardSignal(ctx context.Context, sig os.Signal) error {
	b, ok := sessionutil.SignalsByteMap[sig]
	if !ok {
		return nil
	}

	if err := s.session.SendInputDataMessage(ctx, message.Output, []byte{b}); err != nil {
		return fmt.Errorf("sending control signal: %w", err)
	}

	return nil
}

// handleTerminalResize checks size of terminal every 500ms and sends size data.
//
//nomutant:all wiring only; the size check is in sendSizeIfChanged.
func (s *ShellSession) handleTerminalResize(ctx context.Context) error {
	for {
		select {
		case <-ctx.Done():
			return nil
		default:
			if err := s.sendSizeIfChanged(ctx); err != nil {
				return err
			}

			time.Sleep(ResizeSleepInterval)
		}
	}
}

// sendSizeIfChanged sends the terminal size to the agent when it differs from the last size sent.
func (s *ShellSession) sendSizeIfChanged(ctx context.Context) error {
	const (
		defaultWidth  = 300
		defaultHeight = 100
	)

	width, height, err := s.getTerminalSize()
	if err != nil {
		s.logger.Error("Error getting size of terminal", "error", err)

		width = defaultWidth
		height = defaultHeight
	}

	if s.SizeData.Rows == height && s.SizeData.Cols == width {
		return nil
	}

	sizeData := message.SizeData{
		Cols: width,
		Rows: height,
	}

	s.SizeData = sizeData

	inputSizeData, err := json.Marshal(sizeData)
	if err != nil {
		return fmt.Errorf("marshalling size data: %w", err)
	}

	s.logger.Debug("Sending input size data", "data", string(inputSizeData))

	if err = s.session.SendInputDataMessage(ctx, message.Size, inputSizeData); err != nil {
		return fmt.Errorf("sending size data: %w", err)
	}

	return nil
}

// If running from IDE GetTerminalSizeCall will not work. Supply a fixed width and height value.
func (s *ShellSession) getTerminalSize() (uint32, uint32, error) {
	width, height, err := s.terminalSizer(int(os.Stdin.Fd()))
	if err != nil {
		return 0, 0, fmt.Errorf("getting terminal size: %w", err)
	}

	safeWidth, err := util.SafeUint32(width)
	if err != nil {
		return 0, 0, fmt.Errorf("converting width to uint32: %w", err)
	}

	safeHeight, err := util.SafeUint32(height)
	if err != nil {
		return 0, 0, fmt.Errorf("converting height to uint32: %w", err)
	}

	if safeWidth == 0 || safeHeight == 0 {
		return 0, 0, ErrZeroWidthOrHeight
	}

	return safeWidth, safeHeight, nil
}

// handleKeyboardInput handles input entered by customer on terminal.
//
//nomutant:all wiring only; the input loop is in forwardInput.
func (s *ShellSession) handleKeyboardInput(ctx context.Context) error {
	return s.forwardInput(ctx, os.Stdin)
}

// forwardInput sends what it reads from in to the agent until ctx is done or a read fails.
func (s *ShellSession) forwardInput(ctx context.Context, in io.Reader) error {
	stdinBytes := make([]byte, StdinBufferLimit)
	reader := newContextReader(ctx, bufio.NewReader(in))

	for {
		select {
		case <-ctx.Done():
			return nil
		default:
			stdinBytesLen, err := reader.Read(stdinBytes)
			if err != nil {
				if errors.Is(err, context.Canceled) {
					return nil
				}

				return fmt.Errorf("reading from stdin: %w", err)
			}

			toSend, terminate, err := s.escape.filter(stdinBytes[:stdinBytesLen], s.out)
			if err != nil {
				return err
			}

			if terminate {
				s.logger.Debug("Escape sequence ~. received, terminating session")

				// Stop even when TerminateSession fails: ~. is the way out of an unresponsive session.
				if err := errors.Join(s.terminate(ctx), s.Stop()); err != nil {
					return fmt.Errorf("terminating session on escape sequence: %w", err)
				}

				return nil
			}

			if len(toSend) == 0 {
				continue
			}

			if err := s.session.SendInputDataMessage(ctx, message.Output, toSend); err != nil {
				return fmt.Errorf("sending input data: %w", err)
			}

			// sleep to limit the rate of data transfer
			time.Sleep(time.Millisecond)
		}
	}
}
