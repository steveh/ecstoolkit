// Package sessionutil contains utility methods required to start session.
package sessionutil

import "io"

// IO is where a session reads input and writes output.
type IO struct {
	Stdin  io.Reader
	Stdout io.Writer
}
