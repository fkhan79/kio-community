package config

import (
	"bytes"
	"fmt"
	"log/slog"
	"strings"
	"testing"
)

func TestLoadRequiresRootCredentials(t *testing.T) {
	if _, err := LoadWithEnv(nil, nil); err == nil {
		t.Fatal("expected error when root-user and root-password are missing")
	}
	if _, err := LoadWithEnv([]string{"--root-user", "admin"}, nil); err == nil {
		t.Fatal("expected error when root-password is missing")
	}
	if _, err := LoadWithEnv([]string{"--root-password", "secret"}, nil); err == nil {
		t.Fatal("expected error when root-user is missing")
	}
}

func TestLoadDefaults(t *testing.T) {
	cfg, err := LoadWithEnv([]string{"--root-user", "admin", "--root-password", "secret"}, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.DataDir != DefaultDataDir {
		t.Fatalf("DataDir = %q, want %q", cfg.DataDir, DefaultDataDir)
	}
	if cfg.APIAddr != ":9000" {
		t.Fatalf("APIAddr = %q, want :9000", cfg.APIAddr)
	}
	if cfg.ConsoleAddr != ":9001" {
		t.Fatalf("ConsoleAddr = %q, want :9001", cfg.ConsoleAddr)
	}
	if cfg.LogLevel != "info" || cfg.LogFormat != "json" {
		t.Fatalf("unexpected logging defaults: level=%q format=%q", cfg.LogLevel, cfg.LogFormat)
	}
	if cfg.NoConsole || cfg.ConsoleBasePath != "/" {
		t.Fatalf("unexpected console defaults: no=%v base=%q", cfg.NoConsole, cfg.ConsoleBasePath)
	}
	if !cfg.Airgap {
		t.Fatalf("Airgap = false, want true")
	}
}

func TestLoadPrecedence(t *testing.T) {
	env := map[string]string{
		"KIO_DATA_DIR":          "/env/data",
		"KIO_API_ADDR":          ":19000",
		"KIO_CONSOLE_ADDR":      ":19001",
		"KIO_ROOT_USER":         "envuser",
		"KIO_ROOT_PASSWORD":     "envpassword",
		"KIO_LOG_LEVEL":         "warn",
		"KIO_LOG_FORMAT":        "text",
		"KIO_LICENSE_FILE":      "/env/kio.lic",
		"KIO_NO_CONSOLE":        "true",
		"KIO_CONSOLE_BASE_PATH": "console/",
		"KIO_TLS_CERT":          "/env/cert.pem",
		"KIO_TLS_KEY":           "/env/key.pem",
		"KIO_AIRGAP":            "false",
	}
	getenv := func(k string) string { return env[k] }

	// Env overrides defaults.
	cfg, err := LoadWithEnv(nil, getenv)
	if err != nil {
		t.Fatalf("env load error: %v", err)
	}
	if cfg.DataDir != "/env/data" || cfg.APIAddr != ":19000" || cfg.ConsoleAddr != ":19001" ||
		cfg.RootUser != "envuser" || cfg.RootPassword.Value() != "envpassword" ||
		cfg.LogLevel != "warn" || cfg.LogFormat != "text" ||
		cfg.LicenseFile != "/env/kio.lic" || !cfg.NoConsole ||
		cfg.ConsoleBasePath != "/console" || cfg.TLSCert != "/env/cert.pem" ||
		cfg.TLSKey != "/env/key.pem" || cfg.Airgap {
		t.Fatalf("env precedence mismatch: %#v", cfg)
	}

	// CLI flags override env vars.
	args := []string{
		"--data-dir", "/cli/data",
		"--api-addr", ":29000",
		"--console-addr", ":29001",
		"--root-user", "cliuser",
		"--root-password", "clipassword",
		"--log-level", "debug",
		"--log-format", "json",
		"--license-file", "/cli/kio.lic",
		"--no-console=false",
		"--console-base-path", "/admin/",
		"--tls-cert", "/cli/cert.pem",
		"--tls-key", "/cli/key.pem",
		"--airgap=true",
	}
	cfg, err = LoadWithEnv(args, getenv)
	if err != nil {
		t.Fatalf("cli load error: %v", err)
	}
	if cfg.DataDir != "/cli/data" || cfg.APIAddr != ":29000" || cfg.ConsoleAddr != ":29001" ||
		cfg.RootUser != "cliuser" || cfg.RootPassword.Value() != "clipassword" ||
		cfg.LogLevel != "debug" || cfg.LogFormat != "json" ||
		cfg.LicenseFile != "/cli/kio.lic" || cfg.NoConsole ||
		cfg.ConsoleBasePath != "/admin" || cfg.TLSCert != "/cli/cert.pem" ||
		cfg.TLSKey != "/cli/key.pem" || !cfg.Airgap {
		t.Fatalf("cli precedence mismatch: %#v", cfg)
	}
}

func TestLoadValidationErrors(t *testing.T) {
	_, err := LoadWithEnv([]string{"--root-user", "u", "--root-password", "p"}, func(k string) string {
		if k == "KIO_AIRGAP" {
			return "not-a-bool"
		}
		return ""
	})
	if err == nil {
		t.Fatal("expected error for invalid KIO_AIRGAP")
	}

	_, err = LoadWithEnv([]string{"--root-user", "u", "--root-password", "p", "--tls-cert", "/only-cert.pem"}, nil)
	if err == nil {
		t.Fatal("expected error when only --tls-cert is provided")
	}

	_, err = LoadWithEnv([]string{"--root-user", "u", "--root-password", "p", "--log-level", "trace"}, nil)
	if err == nil {
		t.Fatal("expected error for invalid log-level")
	}

	_, err = LoadWithEnv([]string{"--root-user", "u", "--root-password", "p", "--log-format", "xml"}, nil)
	if err == nil {
		t.Fatal("expected error for invalid log-format")
	}
}

func TestSecretRedaction(t *testing.T) {
	s := Secret("super-secret-value")
	if got := s.String(); got != "[REDACTED]" {
		t.Fatalf("String() = %q, want [REDACTED]", got)
	}
	if got := fmt.Sprintf("%s", s); got != "[REDACTED]" {
		t.Fatalf("fmt %%s = %q, want [REDACTED]", got)
	}
	if s.Value() != "super-secret-value" {
		t.Fatalf("Value() mismatch")
	}

	cfg := Config{
		DataDir:         "./data",
		APIAddr:         ":9000",
		ConsoleAddr:     ":9001",
		RootUser:        "admin-secret-user",
		RootPassword:    Secret("admin-secret-pass"),
		LogLevel:        "info",
		LogFormat:       "json",
		ConsoleBasePath: "/",
		Airgap:          true,
	}
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	logger.Info("startup", "config", cfg)
	out := buf.String()
	if strings.Contains(out, "admin-secret-pass") || strings.Contains(out, "admin-secret-user") {
		t.Fatalf("secret leaked in logs: %s", out)
	}
	if !strings.Contains(out, "[REDACTED]") {
		t.Fatalf("expected [REDACTED] in logs: %s", out)
	}
}
