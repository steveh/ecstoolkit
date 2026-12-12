package sessionutil

import (
	"fmt"
	"io"
	"log/slog"

	"github.com/steveh/ecstoolkit/internal/message"
)

// DisplayMode writes agent output for the user.
type DisplayMode struct {
	logger *slog.Logger
	out    io.Writer
}

// NewDisplayMode creates a DisplayMode that writes to out.
func NewDisplayMode(logger *slog.Logger, out io.Writer) DisplayMode {
	return DisplayMode{
		logger: logger.With("subsystem", "DisplayMode"),
		out:    out,
	}
}

// DisplayMessage writes the message payload, logging a failure to write.
func (d *DisplayMode) DisplayMessage(message message.ClientMessage) {
	if _, err := fmt.Fprint(d.out, string(message.Payload)); err != nil {
		d.logger.Error("Error writing message to output", "error", err)
	}
}
