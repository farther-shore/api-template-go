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

// retryDelays is how long to wait before each new attempt to load the SDK's
// configuration. The last one repeats.
var retryDelays = []time.Duration{time.Second, 2 * time.Second, 5 * time.Second, 10 * time.Second}

const (
	// readyAttemptTimeout bounds one attempt to load the SDK's configuration.
	readyAttemptTimeout = 30 * time.Second
	// maxUsageReserve is the longest part of the shutdown allowance kept back
	// for usage that is still being delivered once requests have finished.
	maxUsageReserve = 2 * time.Second
)

// run is the whole program. It takes its environment and output as arguments
// so a test can start the real server. The extra options are for that test: they
// connect the SDK to a stand-in for Farther Shore.
func run(ctx context.Context, getenv func(string) string, stderr io.Writer, extra ...backend.Option) error {
	ctx, stop := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	cfg, err := config.Load(getenv)
	if err != nil {
		return err
	}
	logger := slog.New(slog.NewJSONHandler(stderr, &slog.HandlerOptions{Level: cfg.LogLevel}))

	fs, err := backend.New(append(sdkOptions(cfg, logger), extra...)...)
	if err != nil {
		return err
	}

	service := api.NewServer(logger, fs)
	server := &http.Server{
		Handler:           service,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		IdleTimeout:       2 * time.Minute,
		// No WriteTimeout: it would cut off streaming responses. Set a deadline
		// per handler with http.ResponseController where one is wanted.
		ErrorLog: slog.NewLogLogger(logger.Handler(), slog.LevelError),
	}
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", net.JoinHostPort(cfg.Host, cfg.Port))
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	logger.Info("listening", "addr", listener.Addr().String())

	// The port is open before the SDK loads its configuration, so /healthz
	// answers even when the secret key is wrong and the host can tell a
	// misconfigured service from a crashed one. Until it has loaded, /readyz
	// answers 503 with a one-word cause and protected routes refuse requests.
	go loadUntilReady(ctx, logger, reportTo(service.Readiness, readyWithRoutes(logger, fs, service.Routes)), retryDelays)

	serveErr := make(chan error, 1)
	go func() { serveErr <- server.Serve(listener) }()

	select {
	case err := <-serveErr:
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
	}
	// A probe on a connection that is still open says why it is turned away.
	service.Readiness.Stop()
	logger.Info("shutting down")
	// One allowance covers the whole shutdown. In-flight requests get all of
	// it but the last part, which is kept back for usage. Usage reported after
	// a response started may still be on its way, so the SDK is shut down
	// after the server has stopped taking requests.
	stopped := context.WithoutCancel(ctx)
	deadline := time.Now().Add(cfg.ShutdownTimeout)
	requestsCtx, cancelRequests := context.WithDeadline(stopped, deadline.Add(-usageReserve(cfg.ShutdownTimeout)))
	defer cancelRequests()
	usageCtx, cancelUsage := context.WithDeadline(stopped, deadline)
	defer cancelUsage()
	err = errors.Join(server.Shutdown(requestsCtx), fs.Shutdown(usageCtx))
	if serve := <-serveErr; !errors.Is(serve, http.ErrServerClosed) {
		err = errors.Join(err, serve)
	}
	return err
}

// loadUntilReady loads the SDK's configuration through ready, trying again
// until it succeeds or ctx ends. A platform that cannot be reached, or a
// backend that is not declared yet, is logged and heals on its own once the
// cause is fixed; it never stops the process. It reports whether the
// configuration was loaded.
func loadUntilReady(ctx context.Context, logger *slog.Logger, ready func(context.Context) error, delays []time.Duration) bool {
	for attempt := 0; ; attempt++ {
		attemptCtx, cancel := context.WithTimeout(ctx, readyAttemptTimeout)
		err := ready(attemptCtx)
		cancel()
		if err == nil {
			logger.InfoContext(ctx, "ready")
			return true
		}
		if ctx.Err() != nil {
			return false
		}
		wait := delays[min(attempt, len(delays)-1)]
		logger.WarnContext(ctx, "Farther Shore is not ready; protected routes refuse requests until it is",
			"error", err, "attempt", attempt+1, "retry_in_ms", wait.Milliseconds())
		select {
		case <-ctx.Done():
			return false
		case <-time.After(wait):
		}
	}
}

// readyWithRoutes returns what loadUntilReady calls: it loads the SDK's
// configuration, and compares the routes this service serves with the ones
// the business declares. A difference is logged and reported to the platform,
// which records it; it never stops the service.
func readyWithRoutes(logger *slog.Logger, fs *backend.Client, routes []backend.Route) func(context.Context) error {
	return func(ctx context.Context) error {
		report, err := fs.ReadyWithRoutes(ctx, routes...)
		if err != nil {
			return err
		}
		logger.InfoContext(ctx, "routes compared", "routes_in_sync", report.InSync)
		if report.ReportError != nil {
			logger.WarnContext(ctx, "the route comparison was not reported", "error", report.ReportError)
		}
		return nil
	}
}

// reportTo returns ready, telling readiness how each attempt ended so that
// GET /readyz can name why the service is not ready.
func reportTo(readiness *api.Readiness, ready func(context.Context) error) func(context.Context) error {
	return func(ctx context.Context) error {
		if err := ready(ctx); err != nil {
			readiness.LoadFailed(err)
			return err
		}
		readiness.Loaded()
		return nil
	}
}

// usageReserve is the part of the shutdown allowance kept back for usage: at
// most maxUsageReserve, and never more than half of a short allowance.
func usageReserve(timeout time.Duration) time.Duration {
	return min(maxUsageReserve, timeout/2)
}

// sdkOptions passes the service's configuration to the SDK. It is the one place
// the SDK is set up.
func sdkOptions(cfg config.Config, logger *slog.Logger) []backend.Option {
	options := []backend.Option{
		backend.WithSecretKey(cfg.SecretKey),
		backend.WithAPIURL(cfg.FartherShoreURL),
		backend.WithInstanceID(cfg.InstanceID),
		backend.WithLogger(logger),
	}
	if cfg.Backend != "" {
		options = append(options, backend.WithBackend(cfg.Backend))
	}
	if cfg.Environment != nil {
		options = append(options, backend.WithEnvironment(*cfg.Environment))
	}
	return options
}
