package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"api/internal/api"
	"api/internal/config"

	backend "github.com/farther-shore/backend-go"
	"github.com/farther-shore/backend-go/backendtest"
)

// TestRun starts the whole program on a real port, sends it a signed request
// over HTTP, and shuts it down the way a container host would.
func TestRun(t *testing.T) {
	platform := backendtest.NewPlatform(t, backendtest.WithPreview("env_preview"))
	port := freePort(t)
	env := map[string]string{
		config.EnvHost: "127.0.0.1", config.EnvPort: port, config.EnvSecretKey: backendtest.SecretKey, config.EnvFartherShoreURL: platform.URL,
		config.EnvShutdownTimeout: "20", config.EnvBackend: backendtest.BackendID, config.EnvEnvironment: "production",
	}
	ctx, cancel := context.WithCancel(context.Background())
	var logs syncBuffer
	done := make(chan error, 1)
	go func() {
		done <- run(ctx, func(key string) string { return env[key] }, &logs,
			backend.WithTrustedRoots(platform.Root()), backend.WithHTTPClient(platform.HTTPClient()))
	}()

	base := "http://127.0.0.1:" + port
	waitForReady(t, base+"/healthz")
	// Ready follows the SDK's configuration, which loads in the background.
	waitForReady(t, base+"/readyz")
	// Loading also compares the routes this service serves with the ones the
	// business declares, and says what it found.
	waitForLog(t, &logs, `"routes_in_sync":`)
	waitForLog(t, &logs, `"msg":"ready"`)

	req, _ := http.NewRequest("POST", base+"/v1/example", strings.NewReader(`{"message":"Hi"}`))
	platform.Sign(req, backendtest.Member("org_1", "mem_1"))
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Errorf("signed request: status %d", res.StatusCode)
	}
	if _, ok := backendtest.HeaderUsage(res.Header); !ok {
		t.Error("the response carries no usage")
	}

	// The process serves production alone, as its environment variables say.
	preview, _ := http.NewRequest("POST", base+"/v1/example", strings.NewReader(`{"message":"Hi"}`))
	platform.Sign(preview, backendtest.Member("org_1", "mem_1"), backendtest.Environment("env_preview"))
	refused, err := http.DefaultClient.Do(preview)
	if err != nil {
		t.Fatal(err)
	}
	refused.Body.Close()
	if refused.StatusCode != http.StatusUnauthorized {
		t.Errorf("a preview's request: status %d, want 401", refused.StatusCode)
	}

	// A connection the client opened but never used counts as busy for its
	// first five seconds, so the shutdown allowance must be longer than that.
	http.DefaultClient.CloseIdleConnections()
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("run returned %v after a clean shutdown", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("run did not return after its context was cancelled")
	}
	if !strings.Contains(logs.String(), `"msg":"listening"`) {
		t.Errorf("no structured startup log: %s", logs.String())
	}
}

func TestRunRefusesToStartWithoutASecretKey(t *testing.T) {
	err := run(context.Background(), func(string) string { return "" }, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), config.EnvSecretKey) {
		t.Errorf("err = %v", err)
	}
}

// A deploy log shows one line for each problem, each under the service's
// name, and nothing else.
func TestABadConfigurationIsReportedOneLinePerProblem(t *testing.T) {
	values := map[string]string{config.EnvPort: "http", config.EnvSecretKey: "sk_live_wrong", config.EnvBackend: "backend"}
	err := run(context.Background(), func(key string) string { return values[key] }, &bytes.Buffer{})
	if err == nil {
		t.Fatal("run started with a bad configuration")
	}
	var stderr bytes.Buffer
	report(&stderr, err)
	const want = "api: PORT \"http\" is not a port number\n" +
		"api: FS_SECRET_KEY must start with fsrt_live_ or fsrt_test_\n" +
		"api: FS_BACKEND is set but FS_ENVIRONMENT is not. Set FS_ENVIRONMENT to production " +
		"or to the name of a preview environment, or unset FS_BACKEND\n"
	if stderr.String() != want {
		t.Errorf("stderr = %q, want %q", stderr.String(), want)
	}
}

// A problem the SDK finds with its options is reported the same way.
func TestAnOptionTheSDKRefusesIsReportedOnOneLine(t *testing.T) {
	values := map[string]string{config.EnvSecretKey: backendtest.SecretKey, config.EnvBackend: "backend", config.EnvEnvironment: "*"}
	err := run(context.Background(), func(key string) string { return values[key] }, &bytes.Buffer{})
	if err == nil {
		t.Fatal("run started with a wildcard environment")
	}
	var stderr bytes.Buffer
	report(&stderr, err)
	line, rest, _ := strings.Cut(stderr.String(), "\n")
	if !strings.HasPrefix(line, "api: ") || rest != "" {
		t.Errorf("stderr = %q, want one line under the service's name", stderr.String())
	}
}

// TestLoadUntilReadyKeepsTrying proves a failed load is tried again, with the
// last delay repeating, until it succeeds.
func TestLoadUntilReadyKeepsTrying(t *testing.T) {
	var logs syncBuffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	attempts := 0
	ready := func(context.Context) error {
		attempts++
		if attempts < 4 {
			return errors.New("no backend is declared yet")
		}
		return nil
	}
	if !loadUntilReady(context.Background(), logger, ready, []time.Duration{time.Millisecond, 2 * time.Millisecond}) {
		t.Fatal("the configuration was not loaded")
	}
	if attempts != 4 {
		t.Errorf("attempts = %d, want 4", attempts)
	}
	if got := strings.Count(logs.String(), `"level":"WARN"`); got != 3 {
		t.Errorf("%d warnings, want one per failed attempt: %s", got, logs.String())
	}
	for _, want := range []string{"no backend is declared yet", `"attempt":1`, `"retry_in_ms":1`, `"retry_in_ms":2`, `"msg":"ready"`} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("the log does not say %s: %s", want, logs.String())
		}
	}
}

// TestLoadUntilReadyStopsWithTheProcess proves the wait between attempts
// ends when the process is told to stop.
func TestLoadUntilReadyStopsWithTheProcess(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	logger := slog.New(slog.NewJSONHandler(&syncBuffer{}, nil))
	attempts := 0
	ready := func(context.Context) error {
		attempts++
		cancel()
		return errors.New("unreachable")
	}
	done := make(chan bool, 1)
	go func() { done <- loadUntilReady(ctx, logger, ready, []time.Duration{time.Hour}) }()
	select {
	case loaded := <-done:
		if loaded || attempts != 1 {
			t.Errorf("loaded = %v after %d attempts, want false after 1", loaded, attempts)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the wait did not end when the context was cancelled")
	}
}

// TestReportToTellsReadinessHowEachAttemptEnded proves the cause /readyz
// names follows the attempts to load the configuration.
func TestReportToTellsReadinessHowEachAttemptEnded(t *testing.T) {
	readiness := api.NewReadiness()
	failures := []error{
		&backend.Error{Code: backend.ErrorCodeInvalidToken, Message: "the key was rejected"},
		errors.New("no backend is declared yet"),
	}
	var seen []api.NotReadyCode
	note := func() {
		code, _ := readiness.NotReady(false)
		seen = append(seen, code)
	}
	note()
	ready := reportTo(readiness, func(context.Context) error {
		if len(failures) == 0 {
			return nil
		}
		err := failures[0]
		failures = failures[1:]
		return err
	})
	for range 2 {
		if err := ready(context.Background()); err == nil {
			t.Fatal("a failed attempt was reported as loaded")
		}
		note()
	}
	if err := ready(context.Background()); err != nil {
		t.Fatal(err)
	}
	want := []api.NotReadyCode{api.NotReadyStarting, api.NotReadyKeyRejected, api.NotReadyUnavailable}
	if !slices.Equal(seen, want) {
		t.Errorf("causes = %v, want %v", seen, want)
	}
	if code, notReady := readiness.NotReady(true); notReady {
		t.Errorf("loaded, yet not ready with %q", code)
	}
}

func TestUsageReserve(t *testing.T) {
	for timeout, want := range map[time.Duration]time.Duration{
		20 * time.Second: 2 * time.Second,
		4 * time.Second:  2 * time.Second,
		2 * time.Second:  time.Second,
	} {
		if got := usageReserve(timeout); got != want {
			t.Errorf("usageReserve(%s) = %s, want %s", timeout, got, want)
		}
	}
}

func freePort(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	_, port, _ := net.SplitHostPort(listener.Addr().String())
	return port
}

func waitForReady(t *testing.T, url string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if res, err := http.Get(url); err == nil {
			res.Body.Close()
			if res.StatusCode == http.StatusOK {
				return
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("%s was not ready in time", url)
}

// waitForLog waits until the logs contain want. A line is written a moment
// after the probe that follows it turns ready.
func waitForLog(t *testing.T, logs *syncBuffer, want string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(logs.String(), want) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("no %s in the logs: %s", want, logs.String())
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
