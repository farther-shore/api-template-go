package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"api/internal/api"
	"api/internal/config"

	backend "github.com/farther-shore/backend-go"
)

// run is the whole program. It takes its environment and output as arguments
// so a test can start the real server.
func run(ctx context.Context, getenv func(string) string, stderr io.Writer) error {
	ctx, stop := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	cfg, err := config.Load(getenv)
	if err != nil {
		return err
	}
	logger := slog.New(slog.NewJSONHandler(stderr, &slog.HandlerOptions{Level: cfg.LogLevel}))

	fs, err := backend.New(
		backend.WithSecretKey(cfg.SecretKey),
		backend.WithAPIURL(cfg.FartherShoreURL),
		backend.WithInstanceID(cfg.InstanceID),
		backend.WithLogger(func(format string, args ...any) { logger.Warn(fmt.Sprintf(format, args...)) }),
	)
	if err != nil {
		return err
	}

	server := &http.Server{
		Handler:           api.NewServer(logger, fs),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		IdleTimeout:       2 * time.Minute,
		// No WriteTimeout: it would cut off streaming responses. Set a deadline
		// per handler with http.ResponseController where one is wanted.
		ErrorLog: slog.NewLogLogger(logger.Handler(), slog.LevelError),
	}
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", net.JoinHostPort("", cfg.Port))
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	logger.Info("listening", "addr", listener.Addr().String())

	// The port is open before the SDK loads its configuration, so /healthz
	// answers even when the secret key is wrong and the host can tell a
	// misconfigured service from a crashed one.
	go func() {
		readyCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		if err := fs.Ready(readyCtx); err != nil {
			logger.Error("Farther Shore is not ready; protected routes will refuse requests", "error", err)
		}
	}()

	serveErr := make(chan error, 1)
	go func() { serveErr <- server.Serve(listener) }()

	select {
	case err := <-serveErr:
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
	}
	logger.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cfg.ShutdownTimeout)
	defer cancel()
	// Usage reported after a response started may still be on its way, so the
	// SDK is shut down after the server has stopped taking requests.
	err = errors.Join(server.Shutdown(shutdownCtx), fs.Shutdown(shutdownCtx))
	if serve := <-serveErr; !errors.Is(serve, http.ErrServerClosed) {
		err = errors.Join(err, serve)
	}
	return err
}
