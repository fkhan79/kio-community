package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/atlascoresoft/kio/internal/api"
	"github.com/atlascoresoft/kio/internal/config"
	"github.com/atlascoresoft/kio/internal/health"
	"github.com/atlascoresoft/kio/internal/license"
	"github.com/atlascoresoft/kio/internal/logging"
	"github.com/atlascoresoft/kio/internal/storage"
	"github.com/atlascoresoft/kio/web"
)

// Version is set at build time via -ldflags "-X main.Version=...".
var Version = "0.1.0"

func main() {
	cfg, err := config.Load(os.Args[1:])
	if err != nil {
		fmt.Fprintf(os.Stderr, "kio: configuration error: %v\n", err)
		os.Exit(1)
	}

	logger := logging.New(cfg.LogLevel, cfg.LogFormat)

	licMgr, err := license.NewManager()
	if err != nil {
		logger.Error("license.init_failed", "error", err.Error())
		os.Exit(1)
	}
	if cfg.LicenseFile != "" {
		if err := licMgr.LoadFile(cfg.LicenseFile); err != nil {
			logger.Error("license.load_failed", "error", err.Error())
			os.Exit(1)
		}
	}

	store, err := storage.New(cfg.DataDir)
	if err != nil {
		logger.Error("storage.init_failed", "error", err.Error())
		os.Exit(1)
	}
	if err := store.EnsureInitialized(); err != nil {
		logger.Error("storage.init_failed", "error", err.Error())
		os.Exit(1)
	}

	checker := health.NewChecker(cfg.DataDir, logger)

	var tlsCfg *tls.Config
	if cfg.TLSCert != "" && cfg.TLSKey != "" {
		cert, err := tls.LoadX509KeyPair(cfg.TLSCert, cfg.TLSKey)
		if err != nil {
			logger.Error("tls.load_failed", "error", err.Error())
			os.Exit(1)
		}
		tlsCfg = &tls.Config{
			MinVersion:   tls.VersionTLS12,
			Certificates: []tls.Certificate{cert},
		}
	}

	s3Ln, err := listen(cfg.APIAddr, tlsCfg)
	if err != nil {
		logger.Error("server.s3_listen_failed", "addr", cfg.APIAddr, "error", err.Error())
		os.Exit(1)
	}
	s3Server := &http.Server{
		Addr:              cfg.APIAddr,
		Handler:           api.NewS3Handler(store, logger),
		ReadHeaderTimeout: 10 * time.Second,
	}

	var consoleLn net.Listener
	var consoleServer *http.Server
	if !cfg.NoConsole {
		consoleLn, err = listen(cfg.ConsoleAddr, tlsCfg)
		if err != nil {
			_ = s3Ln.Close()
			logger.Error("server.console_listen_failed", "addr", cfg.ConsoleAddr, "error", err.Error())
			os.Exit(1)
		}
		consoleServer = &http.Server{
			Addr: cfg.ConsoleAddr,
			Handler: api.NewConsoleHandler(api.ConsoleDeps{
				Config:         cfg,
				Store:          store,
				Health:         checker,
				License:        licMgr.Registry(),
				LicenseManager: licMgr,
				Logger:         logger,
				WebFS:          web.DistFS,
				Version:        Version,
			}),
			ReadHeaderTimeout: 10 * time.Second,
		}
	}

	errCh := make(chan error, 2)
	go func() {
		logger.Info("server.s3_listening",
			"addr", s3Ln.Addr().String(),
			"tls", tlsCfg != nil,
			"version", Version,
			"config", cfg,
		)
		if err := s3Server.Serve(s3Ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	if consoleServer != nil && consoleLn != nil {
		go func() {
			logger.Info("server.console_listening",
				"addr", consoleLn.Addr().String(),
				"tls", tlsCfg != nil,
				"base_path", cfg.ConsoleBasePath,
				"edition", licMgr.Tier(),
			)
			if err := consoleServer.Serve(consoleLn); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errCh <- err
			}
		}()
	}

	// Mark startup complete only after storage engine and listeners are initialized.
	checker.MarkStarted()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)

	exitCode := 0
	select {
	case sig := <-sigCh:
		logger.Info("server.shutdown_started", "signal", sig.String())
	case srvErr := <-errCh:
		logger.Error("server.serve_failed", "error", srvErr.Error())
		exitCode = 1
	}

	checker.SetStarted(false)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if consoleServer != nil {
		if err := consoleServer.Shutdown(ctx); err != nil {
			logger.Error("server.console_shutdown_error", "error", err.Error())
		}
	}
	if err := s3Server.Shutdown(ctx); err != nil {
		logger.Error("server.s3_shutdown_error", "error", err.Error())
	}
	logger.Info("server.shutdown_completed")
	if exitCode != 0 {
		os.Exit(exitCode)
	}
}

func listen(addr string, tlsCfg *tls.Config) (net.Listener, error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	if tlsCfg != nil {
		return tls.NewListener(ln, tlsCfg), nil
	}
	return ln, nil
}
