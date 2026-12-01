// Package logging provides leveled, timestamped logging with optional
// console and file destinations for the WYRDCOIN backend.
package logging

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// timeLayout is an ISO-8601 layout with millisecond precision and a UTC
// offset, so log lines are easy to grep and to correlate across files.
const timeLayout = "2006-01-02T15:04:05.000Z07:00"

// Level describes the severity of a log message. Higher values are more
// severe; a Logger only emits messages at or above its configured level.
type Level int

const (
	// LevelDebug is verbose diagnostic output.
	LevelDebug Level = iota
	// LevelInfo is normal operational output.
	LevelInfo
	// LevelWarn is a potentially problematic condition that is not fatal.
	LevelWarn
	// LevelError is a failure that needs attention.
	LevelError
)

// String returns the upper-case name of the level.
func (l Level) String() string {
	switch l {
	case LevelDebug:
		return "DEBUG"
	case LevelInfo:
		return "INFO"
	case LevelWarn:
		return "WARN"
	case LevelError:
		return "ERROR"
	default:
		return fmt.Sprintf("LEVEL(%d)", int(l))
	}
}

// ParseLevel converts a level name into a Level. Matching is
// case-insensitive and tolerates surrounding whitespace as well as
// "warning" as a synonym for "warn". An empty name defaults to LevelInfo
// so that unset configuration still produces useful output.
func ParseLevel(name string) (Level, error) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "debug":
		return LevelDebug, nil
	case "", "info":
		return LevelInfo, nil
	case "warn", "warning":
		return LevelWarn, nil
	case "error":
		return LevelError, nil
	default:
		return LevelInfo, fmt.Errorf("unknown log level %q (want one of: debug, info, warn, error)", name)
	}
}

// Config describes how a Logger should behave. Use DefaultConfig as a
// starting point and override only what is needed.
type Config struct {
	// Level is the minimum severity that is emitted.
	Level Level

	// Console writes log records to Stdout (or os.Stdout when Stdout is nil).
	Console bool

	// Stdout overrides the console destination. It is primarily a seam for
	// tests; leave it nil in production.
	Stdout io.Writer

	// File, when non-empty, receives log records in append mode. Parent
	// directories are created as needed.
	File string

	// FileMode are the permission bits for a newly created log file.
	// It defaults to 0o644.
	FileMode os.FileMode

	// Now supplies timestamps for log records. It defaults to time.Now and
	// exists so tests can produce deterministic output.
	Now func() time.Time
}

// DefaultConfig returns a Logger configuration that writes info-level and
// above to stdout.
func DefaultConfig() Config {
	return Config{
		Level:    LevelInfo,
		Console:  true,
		FileMode: 0o644,
	}
}

// Logger writes leveled log records to one or more destinations. It is
// safe for concurrent use.
type Logger struct {
	mu      sync.Mutex
	level   Level
	writers []io.Writer
	now     func() time.Time
	closers []io.Closer
}

// NewLogger initializes a console logger for the given level name. It is a
// convenience wrapper around New for the common case where only a level is
// configured.
func NewLogger(level string) (*Logger, error) {
	parsed, err := ParseLevel(level)
	if err != nil {
		return nil, err
	}

	cfg := DefaultConfig()
	cfg.Level = parsed

	return New(cfg)
}

// New initializes a logger from cfg, opening the log file when requested.
// Callers must Close the logger when it is no longer needed. An error is
// returned when no destination is configured or the log file cannot be
// opened.
func New(cfg Config) (*Logger, error) {
	log := &Logger{
		level: cfg.Level,
		now:   cfg.Now,
	}

	if log.now == nil {
		log.now = time.Now
	}

	if cfg.Console {
		out := cfg.Stdout
		if out == nil {
			out = os.Stdout
		}
		log.writers = append(log.writers, out)
	}

	if cfg.File != "" {
		mode := cfg.FileMode
		if mode == 0 {
			mode = 0o644
		}

		if dir := filepath.Dir(cfg.File); dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, fmt.Errorf("failed to create log directory %q: %w", dir, err)
			}
		}

		file, err := os.OpenFile(cfg.File, os.O_APPEND|os.O_CREATE|os.O_WRONLY, mode)
		if err != nil {
			return nil, fmt.Errorf("failed to open log file %q: %w", cfg.File, err)
		}

		log.writers = append(log.writers, file)
		log.closers = append(log.closers, file)
	}

	if len(log.writers) == 0 {
		return nil, fmt.Errorf("logging: no output destination configured (enable console output or set a log file)")
	}

	return log, nil
}

// Level reports the minimum severity the logger will emit.
func (l *Logger) Level() Level {
	l.mu.Lock()
	defer l.mu.Unlock()

	return l.level
}

// SetLevel changes the minimum severity the logger will emit.
func (l *Logger) SetLevel(level Level) {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.level = level
}

// Enabled reports whether a record of the given severity would be emitted.
// Callers can use it to skip building expensive log arguments.
func (l *Logger) Enabled(level Level) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	return level >= l.level
}

// Log emits a record at the given level. When args is empty the format
// string is used verbatim, so messages containing literal % characters are
// not mangled. Use Logf when the message itself needs Sprintf escapes.
func (l *Logger) Log(level Level, format string, args ...any) {
	message := format
	if len(args) > 0 {
		message = fmt.Sprintf(format, args...)
	}

	l.write(level, message)
}

// Logf emits a record at the given level, always passing the message through
// fmt.Sprintf.
func (l *Logger) Logf(level Level, format string, args ...any) {
	l.write(level, fmt.Sprintf(format, args...))
}

// write renders and emits a single record to every configured destination.
func (l *Logger) write(level Level, message string) {
	if !l.Enabled(level) {
		return
	}

	record := fmt.Sprintf("%s [%s] %s\n", l.now().UTC().Format(timeLayout), level, message)

	l.mu.Lock()
	defer l.mu.Unlock()

	for _, w := range l.writers {
		// A logger has nowhere useful to report its own write failures, so
		// they are ignored rather than panicking the caller.
		_, _ = io.WriteString(w, record)
	}
}

// Debug emits a record at LevelDebug.
func (l *Logger) Debug(format string, args ...any) { l.Log(LevelDebug, format, args...) }

// Debugf emits a formatted record at LevelDebug.
func (l *Logger) Debugf(format string, args ...any) { l.Logf(LevelDebug, format, args...) }

// Info emits a record at LevelInfo.
func (l *Logger) Info(format string, args ...any) { l.Log(LevelInfo, format, args...) }

// Infof emits a formatted record at LevelInfo. It is kept as an alias for
// callers that follow the printf naming convention.
func (l *Logger) Infof(format string, args ...any) { l.Logf(LevelInfo, format, args...) }

// Warn emits a record at LevelWarn.
func (l *Logger) Warn(format string, args ...any) { l.Log(LevelWarn, format, args...) }

// Warnf emits a formatted record at LevelWarn.
func (l *Logger) Warnf(format string, args ...any) { l.Logf(LevelWarn, format, args...) }

// Error emits a record at LevelError.
func (l *Logger) Error(format string, args ...any) { l.Log(LevelError, format, args...) }

// Errorf emits a formatted record at LevelError.
func (l *Logger) Errorf(format string, args ...any) { l.Logf(LevelError, format, args...) }

// Close closes any files the logger opened. It is safe to call more than
// once and on a nil logger.
func (l *Logger) Close() error {
	if l == nil {
		return nil
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	var errs []error
	for _, c := range l.closers {
		if err := c.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	l.closers = nil

	return errors.Join(errs...)
}
