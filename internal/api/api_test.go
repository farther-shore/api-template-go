package api

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	backend "github.com/farther-shore/backend-go"
	"github.com/farther-shore/backend-go/backendtest"
)

// newTestServer builds the real handler against a stand-in for Farther
// Shore, which signs requests the way the gateway does.
func newTestServer(t *testing.T) (http.Handler, *backendtest.Platform) {
	t.Helper()
	platform := backendtest.NewPlatform(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return NewServer(logger, platform.Client()), platform
}

func serve(handler http.Handler, req *http.Request) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	return recorder
}

func TestHealthzIsOpen(t *testing.T) {
	handler, _ := newTestServer(t)
	if res := serve(handler, httptest.NewRequest("GET", "/healthz", nil)); res.Code != http.StatusOK {
		t.Fatalf("status = %d", res.Code)
	}
}

func TestProtectedRoutesRefuseUnsignedRequests(t *testing.T) {
	handler, _ := newTestServer(t)
	for _, path := range []string{"/v1/example", "/v1/does-not-exist"} {
		res := serve(handler, httptest.NewRequest("POST", path, strings.NewReader(`{}`)))
		if res.Code != http.StatusUnauthorized || !strings.Contains(res.Body.String(), string(backend.ErrorCodeMissingSignature)) {
			t.Errorf("%s: %d %s", path, res.Code, res.Body)
		}
	}
}

func TestExampleGreetsAMemberAndReportsUsage(t *testing.T) {
	handler, platform := newTestServer(t)
	req := httptest.NewRequest("POST", "/v1/example", strings.NewReader(`{"message":"Hi"}`))
	platform.Sign(req, backendtest.Member("org_1", "mem_1"))
	res := serve(handler, req)

	if res.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", res.Code, res.Body)
	}
	var body map[string]string
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["message"] != "Hi" || body["memberId"] != "mem_1" || body["org"] != "org_1" || body["planId"] == "" {
		t.Errorf("body = %v", body)
	}
	usage, ok := backendtest.HeaderUsage(res.Header())
	if !ok || usage["example_units"]["example_units"] != 1 {
		t.Errorf("usage = %v, %v", usage, ok)
	}
}

func TestExampleRefusals(t *testing.T) {
	member := backendtest.Member("org_1", "mem_1")
	for name, tc := range map[string]struct {
		body   string
		caller backendtest.SignOption
		status int
		code   string
	}{
		"a service account":  {`{}`, backendtest.Service("org_1", "svc_1", "key_1"), 403, string(backend.ErrorCodeMemberSubjectRequired)},
		"malformed JSON":     {`{"message":`, member, 400, string(backend.ErrorCodeInvalidJSON)},
		"a message too long": {`{"message":"` + strings.Repeat("x", 281) + `"}`, member, 422, codeMessageTooLong},
		"a message of 280":   {`{"message":"` + strings.Repeat("x", 280) + `"}`, member, 200, ""},
		"an empty body":      {``, member, 200, ""},
		"a wrong field type": {`{"message":7}`, member, 400, string(backend.ErrorCodeInvalidJSON)},
	} {
		handler, platform := newTestServer(t)
		req := httptest.NewRequest("POST", "/v1/example", strings.NewReader(tc.body))
		platform.Sign(req, tc.caller)
		res := serve(handler, req)
		if res.Code != tc.status || (tc.code != "" && !strings.Contains(res.Body.String(), `"`+tc.code+`"`)) {
			t.Errorf("%s: got %d %s, want %d %s", name, res.Code, res.Body, tc.status, tc.code)
		}
		if _, reported := backendtest.HeaderUsage(res.Header()); reported != (tc.status == 200) {
			t.Errorf("%s: usage reported = %v", name, reported)
		}
	}
}

func TestPanicsBecomeAnInternalError(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	handler := recoverPanics(logger, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("boom")
	}))
	res := serve(handler, httptest.NewRequest("GET", "/", nil))
	if res.Code != http.StatusInternalServerError || strings.Contains(res.Body.String(), "boom") {
		t.Errorf("got %d %s", res.Code, res.Body)
	}
}

func TestReadyzFollowsTheSDK(t *testing.T) {
	platform := backendtest.NewPlatform(t)
	fs := platform.Client()
	handler := NewServer(slog.New(slog.NewTextHandler(io.Discard, nil)), fs)

	if res := serve(handler, httptest.NewRequest("GET", "/readyz", nil)); res.Code != http.StatusServiceUnavailable {
		t.Errorf("before the configuration loads: %d, want 503", res.Code)
	}
	if err := fs.Ready(t.Context()); err != nil {
		t.Fatal(err)
	}
	if res := serve(handler, httptest.NewRequest("GET", "/readyz", nil)); res.Code != http.StatusOK {
		t.Errorf("after the configuration loads: %d, want 200", res.Code)
	}
}

// http.ErrAbortHandler is how a handler asks net/http to drop the connection.
// Turning it into a clean response would hide a broken stream from the caller.
func TestAnAbortedHandlerStaysAborted(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	handler := recoverPanics(logger, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic(http.ErrAbortHandler)
	}))
	recorder := httptest.NewRecorder()
	defer func() {
		if err, ok := recover().(error); !ok || !errors.Is(err, http.ErrAbortHandler) {
			t.Errorf("recovered %v; want the abort passed on", err)
		}
		if recorder.Body.Len() != 0 {
			t.Errorf("an aborted handler wrote a body: %s", recorder.Body)
		}
	}()
	handler.ServeHTTP(recorder, httptest.NewRequest("GET", "/", nil))
}
