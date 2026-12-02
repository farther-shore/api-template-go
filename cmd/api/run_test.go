package main

import (
	"bytes"
	"context"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"api/internal/config"

	"github.com/farther-shore/backend-go/backendtest"
)

// TestRun starts the whole program on a real port, sends it a signed request
// over HTTP, and shuts it down the way a container host would.
func TestRun(t *testing.T) {
	platform := backendtest.NewPlatform(t)
	port := freePort(t)
	env := map[string]string{
		config.EnvPort: port, config.EnvSecretKey: backendtest.SecretKey, config.EnvFartherShoreURL: platform.URL,
		config.EnvShutdownTimeout: "20s",
	}
	ctx, cancel := context.WithCancel(context.Background())
	var logs syncBuffer
	done := make(chan error, 1)
	go func() { done <- run(ctx, func(key string) string { return env[key] }, &logs) }()

	base := "http://127.0.0.1:" + port
	waitForReady(t, base+"/healthz")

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
