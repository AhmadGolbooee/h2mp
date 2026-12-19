// Package logging provides the M0 structured JSON logging foundation.
package logging

import (
	"fmt"
	"io"
	"log/slog"
	"strings"

	"h2mp.local/h2mp/internal/config"
)

// Logger is the minimal structured logger contract for M0 and later components.
type Logger interface {
	Info(msg string, args ...any)
	Error(msg string, args ...any)
	With(args ...any) Logger
}

// Options configures the JSON logger.
type Options struct {
	Level    string
	Service  string
	Version  string
	Redactor config.Redactor
}

// SlogLogger wraps slog with redaction and stable service/version fields.
type SlogLogger struct {
	logger   *slog.Logger
	redactor config.Redactor
}

// New creates a JSON slog logger. Invalid levels return an error.
func New(w io.Writer, opts Options) (*SlogLogger, error) {
	if w == nil {
		return nil, fmt.Errorf("log writer is nil")
	}
	level, err := parseLevel(opts.Level)
	if err != nil {
		return nil, err
	}
	service := opts.Service
	if strings.TrimSpace(service) == "" {
		service = "h2mp"
	}
	redactor := opts.Redactor
	if redactor == nil {
		redactor = config.NewRedactor()
	}
	handler := slog.NewJSONHandler(w, &slog.HandlerOptions{Level: level})
	base := slog.New(handler).With("service", service, "version", opts.Version)
	return &SlogLogger{logger: base, redactor: redactor}, nil
}

func parseLevel(value string) (slog.Level, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "info":
		return slog.LevelInfo, nil
	case "debug":
		return slog.LevelDebug, nil
	case "warn", "warning":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return slog.LevelInfo, fmt.Errorf("invalid log level %q", value)
	}
}

// Info logs an informational message with redacted message and attributes.
func (l *SlogLogger) Info(msg string, args ...any) {
	l.logger.Info(l.redactor.Redact(msg), l.sanitizeArgs(args)...)
}

// Error logs an error message with redacted message and attributes.
func (l *SlogLogger) Error(msg string, args ...any) {
	l.logger.Error(l.redactor.Redact(msg), l.sanitizeArgs(args)...)
}

// With returns a child logger with redacted bound attributes.
func (l *SlogLogger) With(args ...any) Logger {
	return &SlogLogger{
		logger:   l.logger.With(l.sanitizeArgs(args)...),
		redactor: l.redactor,
	}
}

func (l *SlogLogger) sanitizeArgs(args []any) []any {
	out := make([]any, 0, len(args))
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if attr, ok := arg.(slog.Attr); ok {
			out = append(out, l.sanitizeAttr(attr))
			continue
		}
		if key, ok := arg.(string); ok && i+1 < len(args) {
			out = append(out, key, l.sanitizeValue(key, args[i+1]))
			i++
			continue
		}
		out = append(out, l.sanitizeLoose(arg))
	}
	return out
}

func (l *SlogLogger) sanitizeAttr(attr slog.Attr) slog.Attr {
	if sensitiveKey(attr.Key) {
		return slog.String(attr.Key, "[REDACTED]")
	}
	if attr.Value.Kind() == slog.KindString {
		return slog.String(attr.Key, l.redactor.Redact(attr.Value.String()))
	}
	return attr
}

func (l *SlogLogger) sanitizeValue(key string, value any) any {
	if sensitiveKey(key) {
		return "[REDACTED]"
	}
	if err, ok := value.(error); ok {
		return l.redactor.Redact(err.Error())
	}
	if str, ok := value.(string); ok {
		return l.redactor.Redact(str)
	}
	return value
}

func (l *SlogLogger) sanitizeLoose(value any) any {
	if str, ok := value.(string); ok {
		return l.redactor.Redact(str)
	}
	if err, ok := value.(error); ok {
		return l.redactor.Redact(err.Error())
	}
	return value
}

func sensitiveKey(key string) bool {
	switch strings.ToLower(strings.TrimSpace(key)) {
	case "password", "passwd", "secret", "token", "authorization",
		"api_key", "apikey", "recovery_key", "private_key", "master_key", "cookie":
		return true
	default:
		return false
	}
}
