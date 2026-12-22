package config

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strconv"
	"strings"
)

const (
	DefaultDataDir         = "./data"
	DefaultAPIAddr         = ":9000"
	DefaultConsoleAddr     = ":9001"
	DefaultLogLevel        = "info"
	DefaultLogFormat       = "json"
	DefaultConsoleBasePath = "/"
	DefaultNoConsole       = false
	DefaultAirgap          = true
)

// Secret wraps sensitive string values so they are always redacted in logs and formatting.
type Secret string

func (s Secret) Value() string {
	return string(s)
}

func (s Secret) String() string {
	return "[REDACTED]"
}

func (s Secret) GoString() string {
	return "[REDACTED]"
}

func (s Secret) LogValue() slog.Value {
	return slog.StringValue("[REDACTED]")
}

// Config holds runtime settings with precedence: CLI flag > KIO_* env var > default.
type Config struct {
	DataDir         string
	APIAddr         string
	ConsoleAddr     string
	RootUser        string
	RootPassword    Secret
	LogLevel        string
	LogFormat       string
	LicenseFile     string
	NoConsole       bool
	ConsoleBasePath string
	TLSCert         string
	TLSKey          string
	Airgap          bool
}

// LogValue implements slog.LogValuer with secret fields redacted.
func (c Config) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("data_dir", c.DataDir),
		slog.String("api_addr", c.APIAddr),
		slog.String("console_addr", c.ConsoleAddr),
		slog.String("root_user", "[REDACTED]"),
		slog.Any("root_password", c.RootPassword),
		slog.String("log_level", c.LogLevel),
		slog.String("log_format", c.LogFormat),
		slog.Bool("license_configured", c.LicenseFile != ""),
		slog.Bool("no_console", c.NoConsole),
		slog.String("console_base_path", c.ConsoleBasePath),
		slog.Bool("tls_enabled", c.TLSCert != "" && c.TLSKey != ""),
		slog.Bool("airgap", c.Airgap),
	)
}

// Load parses configuration from CLI args and process environment variables
// with precedence: CLI flag > KIO_* env var > safe default.
func Load(args []string) (Config, error) {
	return LoadWithEnv(args, os.Getenv)
}

// LoadWithEnv parses configuration using the supplied getenv lookup function.
func LoadWithEnv(args []string, getenv func(string) string) (Config, error) {
	if getenv == nil {
		getenv = func(string) string { return "" }
	}

	cfg := Config{
		DataDir:         DefaultDataDir,
		APIAddr:         DefaultAPIAddr,
		ConsoleAddr:     DefaultConsoleAddr,
		LogLevel:        DefaultLogLevel,
		LogFormat:       DefaultLogFormat,
		ConsoleBasePath: DefaultConsoleBasePath,
		NoConsole:       DefaultNoConsole,
		Airgap:          DefaultAirgap,
	}

	if v := strings.TrimSpace(getenv("KIO_DATA_DIR")); v != "" {
		cfg.DataDir = v
	}
	if v := strings.TrimSpace(getenv("KIO_API_ADDR")); v != "" {
		cfg.APIAddr = v
	}
	if v := strings.TrimSpace(getenv("KIO_CONSOLE_ADDR")); v != "" {
		cfg.ConsoleAddr = v
	}
	if v := strings.TrimSpace(getenv("KIO_ROOT_USER")); v != "" {
		cfg.RootUser = v
	}
	if v := getenv("KIO_ROOT_PASSWORD"); v != "" {
		cfg.RootPassword = Secret(v)
	}
	if v := strings.TrimSpace(getenv("KIO_LOG_LEVEL")); v != "" {
		cfg.LogLevel = v
	}
	if v := strings.TrimSpace(getenv("KIO_LOG_FORMAT")); v != "" {
		cfg.LogFormat = v
	}
	if v := strings.TrimSpace(getenv("KIO_LICENSE_FILE")); v != "" {
		cfg.LicenseFile = v
	}
	if v := strings.TrimSpace(getenv("KIO_CONSOLE_BASE_PATH")); v != "" {
		cfg.ConsoleBasePath = v
	}
	if v := strings.TrimSpace(getenv("KIO_TLS_CERT")); v != "" {
		cfg.TLSCert = v
	}
	if v := strings.TrimSpace(getenv("KIO_TLS_KEY")); v != "" {
		cfg.TLSKey = v
	}
	if v := strings.TrimSpace(getenv("KIO_NO_CONSOLE")); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return Config{}, fmt.Errorf("invalid KIO_NO_CONSOLE value %q: %w", v, err)
		}
		cfg.NoConsole = b
	}
	if v := strings.TrimSpace(getenv("KIO_AIRGAP")); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return Config{}, fmt.Errorf("invalid KIO_AIRGAP value %q: %w", v, err)
		}
		cfg.Airgap = b
	}

	fs := flag.NewFlagSet("kio", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	dataDir := fs.String("data-dir", cfg.DataDir, "Storage data directory")
	apiAddr := fs.String("api-addr", cfg.APIAddr, "S3 REST API listen address")
	consoleAddr := fs.String("console-addr", cfg.ConsoleAddr, "Control API and UI listen address")
	rootUser := fs.String("root-user", cfg.RootUser, "Root access user (required)")
	rootPassword := fs.String("root-password", cfg.RootPassword.Value(), "Root access password (required)")
	logLevel := fs.String("log-level", cfg.LogLevel, "Log level (debug, info, warn, error)")
	logFormat := fs.String("log-format", cfg.LogFormat, "Log format (json, text)")
	licenseFile := fs.String("license-file", cfg.LicenseFile, "Path to offline Ed25519 .lic file")
	noConsole := fs.Bool("no-console", cfg.NoConsole, "Disable Console/Admin HTTP server")
	consoleBasePath := fs.String("console-base-path", cfg.ConsoleBasePath, "Base path for embedded console SPA")
	tlsCert := fs.String("tls-cert", cfg.TLSCert, "Path to TLS certificate PEM file")
	tlsKey := fs.String("tls-key", cfg.TLSKey, "Path to TLS private key PEM file")
	airgap := fs.Bool("airgap", cfg.Airgap, "Enforce air-gapped zero-telemetry mode")

	if err := fs.Parse(args); err != nil {
		return Config{}, err
	}

	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "data-dir":
			cfg.DataDir = *dataDir
		case "api-addr":
			cfg.APIAddr = *apiAddr
		case "console-addr":
			cfg.ConsoleAddr = *consoleAddr
		case "root-user":
			cfg.RootUser = *rootUser
		case "root-password":
			cfg.RootPassword = Secret(*rootPassword)
		case "log-level":
			cfg.LogLevel = *logLevel
		case "log-format":
			cfg.LogFormat = *logFormat
		case "license-file":
			cfg.LicenseFile = *licenseFile
		case "no-console":
			cfg.NoConsole = *noConsole
		case "console-base-path":
			cfg.ConsoleBasePath = *consoleBasePath
		case "tls-cert":
			cfg.TLSCert = *tlsCert
		case "tls-key":
			cfg.TLSKey = *tlsKey
		case "airgap":
			cfg.Airgap = *airgap
		}
	})

	cfg.LogLevel = strings.ToLower(strings.TrimSpace(cfg.LogLevel))
	switch cfg.LogLevel {
	case "debug", "info", "warn", "warning", "error":
	default:
		return Config{}, fmt.Errorf("invalid log-level %q: must be debug, info, warn, or error", cfg.LogLevel)
	}

	cfg.LogFormat = strings.ToLower(strings.TrimSpace(cfg.LogFormat))
	switch cfg.LogFormat {
	case "json", "text":
	default:
		return Config{}, fmt.Errorf("invalid log-format %q: must be json or text", cfg.LogFormat)
	}

	cfg.TLSCert = strings.TrimSpace(cfg.TLSCert)
	cfg.TLSKey = strings.TrimSpace(cfg.TLSKey)
	if (cfg.TLSCert == "") != (cfg.TLSKey == "") {
		return Config{}, errors.New("both --tls-cert and --tls-key must be provided together")
	}

	cfg.ConsoleBasePath = NormalizeBasePath(cfg.ConsoleBasePath)

	if strings.TrimSpace(cfg.DataDir) == "" {
		return Config{}, errors.New("data-dir must not be empty")
	}
	if strings.TrimSpace(cfg.APIAddr) == "" {
		return Config{}, errors.New("api-addr must not be empty")
	}
	if !cfg.NoConsole && strings.TrimSpace(cfg.ConsoleAddr) == "" {
		return Config{}, errors.New("console-addr must not be empty")
	}
	if strings.TrimSpace(cfg.RootUser) == "" {
		return Config{}, errors.New("root-user is required (set --root-user or KIO_ROOT_USER)")
	}
	if strings.TrimSpace(cfg.RootPassword.Value()) == "" {
		return Config{}, errors.New("root-password is required (set --root-password or KIO_ROOT_PASSWORD)")
	}

	return cfg, nil
}

// NormalizeBasePath returns "/" for empty/root paths, or "/segment..." with a leading
// slash and no trailing slash.
func NormalizeBasePath(raw string) string {
	p := strings.TrimSpace(raw)
	if p == "" || p == "/" {
		return "/"
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	p = strings.TrimRight(p, "/")
	if p == "" {
		return "/"
	}
	return p
}
