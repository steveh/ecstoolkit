package sessionutil

import (
	"fmt"
	"io"
	"log/slog"
	"os"

	"github.com/steveh/ecstoolkit/internal/message"
)

// DisplayMode represents a display mode for Unix-like systems.
type DisplayMode struct {
	logger *slog.Logger
}

// NewDisplayMode creates and initializes a new DisplayMode instance.
func NewDisplayMode(logger *slog.Logger) DisplayMode {
	displayMode := DisplayMode{
		logger: logger.With("subsystem", "DisplayMode"),
	}

	return displayMode
}

// DisplayMessage function displays the output on the screen.
//
//nomutant:all wiring only; the writing and error logging are in writeMessage.
func (d *DisplayMode) DisplayMessage(message message.ClientMessage) {
	d.writeMessage(os.Stdout, message)
}

// writeMessage writes the message payload to out, logging a failure to write.
func (d *DisplayMode) writeMessage(out io.Writer, message message.ClientMessage) {
	if _, err := fmt.Fprint(out, string(message.Payload)); err != nil {
		d.logger.Error("Error writing message to output", "error", err)
	}
}
