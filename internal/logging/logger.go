package logging

import (
	"io"
	"log/slog"
	"os"
	"strings"
)

const RedactedPlaceholder = "[REDACTED]"

var sensitiveKeys = map[string]struct{}{
	"password":       {},
	"root_password":  {},
	"secret":         {},
	"secret_key":     {},
	"access_key":     {},
	"root_user":      {},
	"authorization":  {},
	"token":          {},
	"license_key":    {},
	"x-amz-security": {},
}

// RedactedString wraps a sensitive string so slog always emits "[REDACTED]".
type RedactedString string

func (r RedactedString) LogValue() slog.Value {
	return slog.StringValue(RedactedPlaceholder)
}

func (r RedactedString) String() string {
	return RedactedPlaceholder
}

// New constructs a structured slog.Logger writing to os.Stdout with automatic secret redaction.
func New(level, format string) *slog.Logger {
	return NewWithWriter(os.Stdout, level, format)
}

// NewWithWriter constructs a structured slog.Logger ("json" or "text") writing to w
// with automatic redaction of known sensitive attributes.
func NewWithWriter(w io.Writer, level, format string) *slog.Logger {
	opts := &slog.HandlerOptions{
		Level: parseLevel(level),
		ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
			if isSensitiveKey(a.Key) {
				return slog.String(a.Key, RedactedPlaceholder)
			}
			return a
		},
	}

	var handler slog.Handler
	if strings.EqualFold(strings.TrimSpace(format), "text") {
		handler = slog.NewTextHandler(w, opts)
	} else {
		handler = slog.NewJSONHandler(w, opts)
	}
	return slog.New(handler)
}

func parseLevel(level string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

func isSensitiveKey(key string) bool {
	lower := strings.ToLower(strings.TrimSpace(key))
	if _, ok := sensitiveKeys[lower]; ok {
		return true
	}
	return strings.Contains(lower, "password") ||
		strings.Contains(lower, "secret") ||
		strings.Contains(lower, "authorization")
}
