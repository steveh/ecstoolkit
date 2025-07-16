//go:build windows
// +build windows

// Package sessionutil contains utility methods required to start session.
package sessionutil

import (
	"os"
	"syscall"
)

// SignalsByteMap maps OS signals to their corresponding byte values.
// SIGINT captures Ctrl+C
// SIGQUIT captures Ctrl+\
// (SIGTSTP is not available on Windows)
//
//nolint:gochecknoglobals
var SignalsByteMap = map[os.Signal]byte{
	syscall.SIGINT:  '\003',
	syscall.SIGQUIT: '\x1c',
}

// ControlSignals contains the list of signals that can be used to control the session.
//
//nolint:gochecknoglobals
var ControlSignals = []os.Signal{syscall.SIGINT, syscall.SIGQUIT}
