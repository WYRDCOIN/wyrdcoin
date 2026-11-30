package logging

import (
	"fmt"
)

// Log levels
const (
	DebugLevel = "DEBUG"
	InfoLevel  = "INFO"
	WarnLevel  = "WARN"
	ErrorLevel = "ERROR"
)

// Logger struct
type Logger struct {
	level string
}

// NewLogger creates a new logger instance
func NewLogger(level string) (*Logger, error) {
	if level == "" {
		level = InfoLevel
	}
	return &Logger{level: level}, nil
}

// Log formats and prints a log message
func (l *Logger) Log(level, format string, args ...interface{}) {
	if l.level != "" && level != l.level && level != InfoLevel {
		return
	}
	msg := fmt.Sprintf(format, args...)
	fmt.Printf("[LOG %s] %s\n", level, msg)
}

// Debug logs at debug level
func (l *Logger) Debug(format string, args ...interface{}) {
	l.Log(DebugLevel, format, args...)
}

// Info logs at info level
func (l *Logger) Info(format string, args ...interface{}) {
	l.Log(InfoLevel, format, args...)
}

// Infof is an alias for Info (for compatibility)
func (l *Logger) Infof(format string, args ...interface{}) {
	l.Info(format, args...)
}

// Warn logs at warn level
func (l *Logger) Warn(format string, args ...interface{}) {
	l.Log(WarnLevel, format, args...)
}

// Error logs at error level
func (l *Logger) Error(format string, args ...interface{}) {
	l.Log(ErrorLevel, format, args...)
}
