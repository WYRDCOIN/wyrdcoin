package logging

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// fixedTime is a deterministic timestamp used by tests that assert on the
// exact shape of a log record.
var fixedTime = time.Date(2026, 3, 4, 5, 6, 7, 800_000_000, time.UTC)

func fixedNow() time.Time { return fixedTime }

// newTestLogger returns a logger writing to buf with a frozen clock, plus a
// cleanup that closes it.
func newTestLogger(t *testing.T, buf *bytes.Buffer, level Level) *Logger {
	t.Helper()

	log, err := New(Config{
		Level:   level,
		Console: true,
		Stdout:  buf,
		Now:     fixedNow,
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	t.Cleanup(func() {
		if err := log.Close(); err != nil {
			t.Errorf("Close() error = %v", err)
		}
	})

	return log
}

func TestParseLevel(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    Level
		wantErr bool
	}{
		{name: "debug", input: "debug", want: LevelDebug},
		{name: "info", input: "info", want: LevelInfo},
		{name: "warn", input: "warn", want: LevelWarn},
		{name: "warning synonym", input: "warning", want: LevelWarn},
		{name: "error", input: "error", want: LevelError},
		{name: "uppercase", input: "ERROR", want: LevelError},
		{name: "mixed case", input: "WaRn", want: LevelWarn},
		{name: "surrounding whitespace", input: "  debug  ", want: LevelDebug},
		{name: "empty defaults to info", input: "", want: LevelInfo},
		{name: "unknown", input: "verbose", wantErr: true},
		{name: "trace", input: "trace", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseLevel(tt.input)
			if (err != nil) != tt.wantErr {
				t.Fatalf("ParseLevel(%q) error = %v, wantErr %v", tt.input, err, tt.wantErr)
			}
			if !tt.wantErr && got != tt.want {
				t.Errorf("ParseLevel(%q) = %v, want %v", tt.input, got, tt.want)
			}
		})
	}
}

func TestLevelString(t *testing.T) {
	tests := []struct {
		level Level
		want  string
	}{
		{LevelDebug, "DEBUG"},
		{LevelInfo, "INFO"},
		{LevelWarn, "WARN"},
		{LevelError, "ERROR"},
		{Level(42), "LEVEL(42)"},
	}

	for _, tt := range tests {
		if got := tt.level.String(); got != tt.want {
			t.Errorf("Level(%d).String() = %q, want %q", int(tt.level), got, tt.want)
		}
	}
}

// TestNewLoggerInitialization covers the convenience constructor that main.go
// and the API layer rely on.
func TestNewLoggerInitialization(t *testing.T) {
	t.Run("valid levels", func(t *testing.T) {
		for _, name := range []string{"debug", "info", "warn", "error", "ERROR"} {
			log, err := NewLogger(name)
			if err != nil {
				t.Fatalf("NewLogger(%q) error = %v", name, err)
			}
			if log == nil {
				t.Fatalf("NewLogger(%q) returned nil logger", name)
			}

			want, _ := ParseLevel(name)
			if log.Level() != want {
				t.Errorf("NewLogger(%q).Level() = %v, want %v", name, log.Level(), want)
			}
			if !log.Enabled(LevelError) {
				t.Errorf("NewLogger(%q): error level should always be enabled", name)
			}

			if err := log.Close(); err != nil {
				t.Errorf("Close() error = %v", err)
			}
		}
	})

	t.Run("empty level defaults to info", func(t *testing.T) {
		log, err := NewLogger("")
		if err != nil {
			t.Fatalf("NewLogger(\"\") error = %v", err)
		}
		defer log.Close()

		if log.Level() != LevelInfo {
			t.Errorf("Level() = %v, want %v", log.Level(), LevelInfo)
		}
	})

	t.Run("invalid level is an error", func(t *testing.T) {
		log, err := NewLogger("verbose")
		if err == nil {
			defer log.Close()
			t.Fatalf("NewLogger(\"verbose\") = %v, want error", log)
		}
		if log != nil {
			t.Errorf("NewLogger(\"verbose\") returned %v on error, want nil", log)
		}
	})
}

func TestDefaultConfig(t *testing.T) {
	cfg := DefaultConfig()

	if cfg.Level != LevelInfo {
		t.Errorf("Level = %v, want %v", cfg.Level, LevelInfo)
	}
	if !cfg.Console {
		t.Error("Console = false, want true")
	}
	if cfg.File != "" {
		t.Errorf("File = %q, want empty", cfg.File)
	}
	if cfg.FileMode != 0o644 {
		t.Errorf("FileMode = %v, want %v", cfg.FileMode, os.FileMode(0o644))
	}
}

func TestNewRequiresAnOutputDestination(t *testing.T) {
	log, err := New(Config{Level: LevelInfo})
	if err == nil {
		defer log.Close()
		t.Fatalf("New() with no destination = %v, want error", log)
	}
	if log != nil {
		t.Errorf("New() = %v on error, want nil", log)
	}
	if !strings.Contains(err.Error(), "no output destination") {
		t.Errorf("error = %v, want it to mention the missing destination", err)
	}
}

func TestConsoleOutput(t *testing.T) {
	var buf bytes.Buffer
	log := newTestLogger(t, &buf, LevelDebug)

	log.Debug("debug message")
	log.Info("info message")
	log.Warn("warn message")
	log.Error("error message")

	out := buf.String()
	for _, want := range []string{
		"2026-03-04T05:06:07.800Z [DEBUG] debug message\n",
		"[INFO] info message\n",
		"[WARN] warn message\n",
		"[ERROR] error message\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output %q does not contain %q", out, want)
		}
	}
}

func TestRecordFormat(t *testing.T) {
	var buf bytes.Buffer
	log := newTestLogger(t, &buf, LevelInfo)

	log.Info("server listening on %s:%d", "localhost", 8080)

	want := "2026-03-04T05:06:07.800Z [INFO] server listening on localhost:8080\n"
	if got := buf.String(); got != want {
		t.Errorf("record = %q, want %q", got, want)
	}
}

// TestMessageWithoutArgsIsUnformatted guards against messages that contain
// literal % characters being mangled by Sprintf.
func TestMessageWithoutArgsIsUnformatted(t *testing.T) {
	var buf bytes.Buffer
	log := newTestLogger(t, &buf, LevelInfo)

	literalPercent := "coverage is 100% of the code base"

	// Called through a function value: vet's "non-constant format string"
	// check flags direct calls, but the non-printf methods take a plain
	// message here, which is exactly the behaviour under test.
	logMessage := log.Info
	logMessage(literalPercent)

	log.Infof("100%% coverage reported")

	out := buf.String()
	if !strings.Contains(out, literalPercent) {
		t.Errorf("output = %q, want the literal percent to survive", out)
	}
	if !strings.Contains(out, "100% coverage reported") {
		t.Errorf("output = %q, want Infof to expand %% escapes", out)
	}
}

func TestLevelFiltering(t *testing.T) {
	levels := []Level{LevelDebug, LevelInfo, LevelWarn, LevelError}

	for _, min := range levels {
		for _, msg := range levels {
			name := fmt.Sprintf("min=%s message=%s", min, msg)
			t.Run(name, func(t *testing.T) {
				var buf bytes.Buffer
				log := newTestLogger(t, &buf, min)

				switch msg {
				case LevelDebug:
					log.Debug("hit")
				case LevelInfo:
					log.Info("hit")
				case LevelWarn:
					log.Warn("hit")
				case LevelError:
					log.Error("hit")
				}

				emitted := buf.Len() > 0
				if emitted != (msg >= min) {
					t.Errorf("emitted = %v, want %v (min=%v, msg=%v)", emitted, msg >= min, min, msg)
				}
			})
		}
	}
}

func TestSetLevelAndEnabled(t *testing.T) {
	var buf bytes.Buffer
	log := newTestLogger(t, &buf, LevelInfo)

	if log.Enabled(LevelDebug) {
		t.Error("Enabled(DEBUG) = true with info level, want false")
	}
	if !log.Enabled(LevelError) {
		t.Error("Enabled(ERROR) = false with info level, want true")
	}

	log.SetLevel(LevelError)
	if log.Level() != LevelError {
		t.Errorf("Level() = %v, want %v", log.Level(), LevelError)
	}
	if log.Enabled(LevelWarn) {
		t.Error("Enabled(WARN) = true after SetLevel(ERROR), want false")
	}

	buf.Reset()
	log.Info("suppressed")
	if buf.Len() != 0 {
		t.Errorf("output = %q, want nothing at info level", buf.String())
	}
}

func TestFileOutput(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "wyrdcoin.log")

	log, err := New(Config{Level: LevelDebug, File: path, Now: fixedNow})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	log.Debug("debug to file")
	log.Warn("warn to file")
	if err := log.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}

	got := string(data)
	for _, want := range []string{"[DEBUG] debug to file", "[WARN] warn to file"} {
		if !strings.Contains(got, want) {
			t.Errorf("file contents %q do not contain %q", got, want)
		}
	}
	if !strings.HasPrefix(got, "2026-03-04T05:06:07.800Z [DEBUG]") {
		t.Errorf("file contents %q do not start with the timestamped record", got)
	}
}

// TestFileOutputAppends verifies a restarted process does not truncate the
// log file it inherits.
func TestFileOutputAppends(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wyrdcoin.log")

	first, err := New(Config{Level: LevelInfo, File: path, Now: fixedNow})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	first.Info("first run")
	if err := first.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	second, err := New(Config{Level: LevelInfo, File: path, Now: fixedNow})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	second.Info("second run")
	if err := second.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}

	got := string(data)
	if !strings.Contains(got, "first run") || !strings.Contains(got, "second run") {
		t.Errorf("file contents %q should contain records from both runs", got)
	}
	if lines := strings.Count(got, "\n"); lines != 2 {
		t.Errorf("file has %d lines, want 2 (%q)", lines, got)
	}
}

func TestFileOutputCreatesParentDirectories(t *testing.T) {
	path := filepath.Join(t.TempDir(), "logs", "nested", "wyrdcoin.log")

	log, err := New(Config{Level: LevelInfo, File: path, Now: fixedNow})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer log.Close()

	if _, err := os.Stat(path); err != nil {
		t.Fatalf("log file was not created: %v", err)
	}
}

func TestConsoleAndFileBothReceiveRecords(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wyrdcoin.log")
	var buf bytes.Buffer

	log, err := New(Config{Level: LevelInfo, Console: true, Stdout: &buf, File: path, Now: fixedNow})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer log.Close()

	log.Info("hello both")

	if !strings.Contains(buf.String(), "hello both") {
		t.Errorf("console output = %q, want the record", buf.String())
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	if !strings.Contains(string(data), "hello both") {
		t.Errorf("file contents = %q, want the record", string(data))
	}
}

func TestNewFailsWhenLogFileCannotBeOpened(t *testing.T) {
	// A regular file cannot be a parent directory, so MkdirAll must fail.
	blocker := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(blocker, nil, 0o644); err != nil {
		t.Fatalf("failed to set up blocker file: %v", err)
	}

	log, err := New(Config{Level: LevelInfo, File: filepath.Join(blocker, "wyrdcoin.log")})
	if err == nil {
		defer log.Close()
		t.Fatalf("New() = %v, want error for unopenable log path", log)
	}
	if log != nil {
		t.Errorf("New() = %v on error, want nil", log)
	}
}

func TestCloseIsIdempotentAndNilSafe(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wyrdcoin.log")

	var log *Logger
	if err := log.Close(); err != nil {
		t.Errorf("Close() on nil logger = %v, want nil", err)
	}

	log, err := New(Config{Level: LevelInfo, File: path})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	if err := log.Close(); err != nil {
		t.Errorf("first Close() error = %v", err)
	}
	if err := log.Close(); err != nil {
		t.Errorf("second Close() error = %v", err)
	}
}

// TestConcurrentLogging exercises the mutex protecting the writers; run with
// -race to catch unsynchronized access.
func TestConcurrentLogging(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wyrdcoin.log")
	var buf bytes.Buffer

	log, err := New(Config{Level: LevelDebug, Console: true, Stdout: &buf, File: path})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer log.Close()

	const (
		goroutines = 32
		perWrite   = 25
	)

	var wg sync.WaitGroup
	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < perWrite; i++ {
				log.Debug("goroutine %d message %d", g, i)
				log.Info("info from %d", g)
			}
		}(g)
	}
	wg.Wait()

	want := goroutines * perWrite
	if got := strings.Count(buf.String(), "\n"); got != want*2 {
		t.Errorf("console line count = %d, want %d", got, want*2)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	if got := strings.Count(string(data), "\n"); got != want*2 {
		t.Errorf("file line count = %d, want %d", got, want*2)
	}
}
