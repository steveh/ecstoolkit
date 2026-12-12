// Package log defines the slog levels the toolkit logs at, including Trace.
package log

import (
	"log/slog"
)

// Log levels.
const (
	LevelTrace = slog.Level(-8) //nomutant:invert-negatives constant, evaluated at compile time so coverage never reaches this line
	LevelDebug = slog.LevelDebug
	LevelInfo  = slog.LevelInfo
	LevelWarn  = slog.LevelWarn
	LevelError = slog.LevelError
)
