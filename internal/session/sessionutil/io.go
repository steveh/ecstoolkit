package sessionutil

import (
	"io"
	"os"
	"os/signal"
)

// IO is where a session reads input, writes output and gets control signals.
type IO struct {
	Stdin   io.Reader
	Stdout  io.Writer
	Signals <-chan os.Signal // nil means the session listens for ControlSignals itself
}

// NotifySignals returns signals and a no-op when signals is set. Otherwise it
// returns a channel that receives ControlSignals and a function that stops
// delivery to that channel.
func NotifySignals(signals <-chan os.Signal) (<-chan os.Signal, func()) {
	if signals != nil {
		return signals, func() {}
	}

	notified := make(chan os.Signal, 1)
	signal.Notify(notified, ControlSignals...)

	return notified, func() { signal.Stop(notified) }
}
