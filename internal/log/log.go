package log

import (
	"fmt"
	"os"
)

// Level controls how much output the logger emits.
type Level int

const (
	Verbose Level = iota
	Brief
	Silent
)

// Logger emits status messages with optional ANSI colour.
// Style methods (Info, Muted, Accent, …) return formatted strings;
// callers compose them and pass the result to Verbose/Status.
type Logger struct {
	level Level
	color bool
}

// New returns a Logger for the given verbosity string (verbose|brief|silent).
func New(verbosity string) *Logger {
	l := &Logger{color: detectColor()}
	switch verbosity {
	case "brief":
		l.level = Brief
	case "silent":
		l.level = Silent
	default:
		l.level = Verbose
	}
	return l
}

// detectColor returns true when ANSI colour output is appropriate.
// Checks NO_COLOR, CLICOLOR_FORCE, then whether stdout is a terminal.
func detectColor() bool {
	if os.Getenv("NO_COLOR") != "" {
		return false
	}
	if v := os.Getenv("CLICOLOR_FORCE"); v != "" && v != "0" {
		return true
	}
	fi, err := os.Stdout.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

func (l *Logger) sgr(code string) string {
	if l.color {
		return "\033[" + code + "m"
	}
	return ""
}

func (l *Logger) reset() string {
	if l.color {
		return "\033[0m"
	}
	return ""
}

func (l *Logger) styled(code, text string) string {
	if !l.color {
		return text
	}
	return l.sgr(code) + text + l.reset()
}

// Style helpers — call these to compose a message, then pass it to Verbose/Status.
func (l *Logger) Info(text string) string    { return l.styled("1;36", text) }
func (l *Logger) Success(text string) string { return l.styled("1;32", text) }
func (l *Logger) Warn(text string) string    { return l.styled("1;33", text) }
func (l *Logger) Error(text string) string   { return l.styled("1;31", text) }
func (l *Logger) Muted(text string) string   { return l.styled("2", text) }
func (l *Logger) Accent(text string) string  { return l.styled("1;34", text) }
func (l *Logger) Path(text string) string    { return l.styled("36", text) }
func (l *Logger) Scene(text string) string   { return l.styled("1", text) }

// Verbose prints msg only when verbosity is verbose.
func (l *Logger) Verbose(msg string) {
	if l.level == Verbose {
		fmt.Println(msg)
	}
}

// Status prints msg unless silent.
func (l *Logger) Status(msg string) {
	if l.level != Silent {
		fmt.Println(msg)
	}
}

// LogError always writes to stderr.
func (l *Logger) LogError(msg string) {
	fmt.Fprintln(os.Stderr, l.Error(msg))
}

// LogWarn always writes to stderr and returns the incremented warning count.
func (l *Logger) LogWarn(msg string) {
	fmt.Fprintln(os.Stderr, l.Warn(msg))
}

// Errorf formats and writes to stderr.
func (l *Logger) Errorf(format string, args ...any) {
	l.LogError(fmt.Sprintf(format, args...))
}

// Warnf formats and writes to stderr.
func (l *Logger) Warnf(format string, args ...any) {
	l.LogWarn(fmt.Sprintf(format, args...))
}
