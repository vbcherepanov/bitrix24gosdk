package bitrix24gosdk

import (
	"context"
	"fmt"
	"io"
	"log"
	"os"
)

// LogLevel represents logging severity level.
type LogLevel int

const (
	LogLevelDebug LogLevel = iota
	LogLevelInfo
	LogLevelWarn
	LogLevelError
)

func (l LogLevel) String() string {
	switch l {
	case LogLevelDebug:
		return "DEBUG"
	case LogLevelInfo:
		return "INFO"
	case LogLevelWarn:
		return "WARN"
	case LogLevelError:
		return "ERROR"
	default:
		return "UNKNOWN"
	}
}

// Logger is the interface for logging.
// Implement this to integrate with your preferred logging library.
type Logger interface {
	Debug(ctx context.Context, msg string, keysAndValues ...any)
	Info(ctx context.Context, msg string, keysAndValues ...any)
	Warn(ctx context.Context, msg string, keysAndValues ...any)
	Error(ctx context.Context, msg string, keysAndValues ...any)
}

// NopLogger discards all log messages.
type NopLogger struct{}

func (NopLogger) Debug(context.Context, string, ...any) {}
func (NopLogger) Info(context.Context, string, ...any)  {}
func (NopLogger) Warn(context.Context, string, ...any)  {}
func (NopLogger) Error(context.Context, string, ...any) {}

// StdLogger writes to standard log.Logger.
type StdLogger struct {
	logger *log.Logger
	level  LogLevel
}

// StdLoggerOption configures StdLogger.
type StdLoggerOption func(*StdLogger)

// WithOutput sets the output writer.
func WithOutput(w io.Writer) StdLoggerOption {
	return func(l *StdLogger) {
		l.logger.SetOutput(w)
	}
}

// WithLevel sets the minimum log level.
func WithLevel(level LogLevel) StdLoggerOption {
	return func(l *StdLogger) {
		l.level = level
	}
}

// WithPrefix sets the logger prefix.
func WithPrefix(prefix string) StdLoggerOption {
	return func(l *StdLogger) {
		l.logger.SetPrefix(prefix)
	}
}

// NewStdLogger creates a new StdLogger.
func NewStdLogger(opts ...StdLoggerOption) *StdLogger {
	l := &StdLogger{
		logger: log.New(os.Stderr, "[bitrix24] ", log.LstdFlags),
		level:  LogLevelInfo,
	}
	for _, opt := range opts {
		opt(l)
	}
	return l
}

func (l *StdLogger) log(level LogLevel, msg string, keysAndValues ...any) {
	if level < l.level {
		return
	}

	kvStr := ""
	for i := 0; i+1 < len(keysAndValues); i += 2 {
		kvStr += fmt.Sprintf(" %v=%v", keysAndValues[i], keysAndValues[i+1])
	}

	l.logger.Printf("[%s] %s%s", level, msg, kvStr)
}

func (l *StdLogger) Debug(_ context.Context, msg string, keysAndValues ...any) {
	l.log(LogLevelDebug, msg, keysAndValues...)
}

func (l *StdLogger) Info(_ context.Context, msg string, keysAndValues ...any) {
	l.log(LogLevelInfo, msg, keysAndValues...)
}

func (l *StdLogger) Warn(_ context.Context, msg string, keysAndValues ...any) {
	l.log(LogLevelWarn, msg, keysAndValues...)
}

func (l *StdLogger) Error(_ context.Context, msg string, keysAndValues ...any) {
	l.log(LogLevelError, msg, keysAndValues...)
}

// SlogAdapter wraps log/slog.Logger.
type SlogAdapter struct {
	logFunc func(ctx context.Context, level int, msg string, args ...any)
}

// NewSlogAdapter creates a Logger adapter for log/slog.
func NewSlogAdapter(logFn func(ctx context.Context, level int, msg string, args ...any)) *SlogAdapter {
	return &SlogAdapter{logFunc: logFn}
}

const (
	slogLevelDebug = -4
	slogLevelInfo  = 0
	slogLevelWarn  = 4
	slogLevelError = 8
)

func (a *SlogAdapter) Debug(ctx context.Context, msg string, keysAndValues ...any) {
	a.logFunc(ctx, slogLevelDebug, msg, keysAndValues...)
}

func (a *SlogAdapter) Info(ctx context.Context, msg string, keysAndValues ...any) {
	a.logFunc(ctx, slogLevelInfo, msg, keysAndValues...)
}

func (a *SlogAdapter) Warn(ctx context.Context, msg string, keysAndValues ...any) {
	a.logFunc(ctx, slogLevelWarn, msg, keysAndValues...)
}

func (a *SlogAdapter) Error(ctx context.Context, msg string, keysAndValues ...any) {
	a.logFunc(ctx, slogLevelError, msg, keysAndValues...)
}
