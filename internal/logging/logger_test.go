package logging

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestJSONLoggerRedactsSecrets(t *testing.T) {
	var buf bytes.Buffer
	logger := NewWithWriter(&buf, "info", "json")

	logger.Info("object.put_completed",
		"bucket", "demo",
		"password", "p4ss",
		"root_password", "rootp4ss",
		"access_key", "AKIA123",
		"secret_key", "SECRET456",
		"Authorization", "AWS4-HMAC-SHA256 Credential=...",
		"custom_token", RedactedString("tok-xyz"),
	)

	raw := buf.String()
	for _, forbidden := range []string{"p4ss", "rootp4ss", "AKIA123", "SECRET456", "AWS4-HMAC-SHA256", "tok-xyz"} {
		if strings.Contains(raw, forbidden) {
			t.Fatalf("log leaked %q: %s", forbidden, raw)
		}
	}

	var parsed map[string]any
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		t.Fatalf("invalid JSON log line: %v (%s)", err, raw)
	}
	if parsed["msg"] != "object.put_completed" {
		t.Fatalf("msg = %v, want object.put_completed", parsed["msg"])
	}
	if parsed["bucket"] != "demo" {
		t.Fatalf("bucket = %v, want demo", parsed["bucket"])
	}
	for _, key := range []string{"password", "root_password", "access_key", "secret_key", "Authorization", "custom_token"} {
		if parsed[key] != RedactedPlaceholder {
			t.Fatalf("%s = %v, want %q", key, parsed[key], RedactedPlaceholder)
		}
	}
}

func TestTextLoggerRedactsSecrets(t *testing.T) {
	var buf bytes.Buffer
	logger := NewWithWriter(&buf, "debug", "text")

	logger.Debug("server.debug", "password", "plain-secret")
	raw := buf.String()
	if strings.Contains(raw, "plain-secret") {
		t.Fatalf("text log leaked secret: %s", raw)
	}
	if !strings.Contains(raw, RedactedPlaceholder) {
		t.Fatalf("expected redacted placeholder in text log: %s", raw)
	}
}
