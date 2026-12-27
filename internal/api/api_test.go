package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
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

// A probe answers HEAD as it answers GET.
func TestProbesAnswerHead(t *testing.T) {
	handler, _ := newTestServer(t)
	for path, want := range map[string]int{"/healthz": http.StatusOK, "/readyz": http.StatusServiceUnavailable} {
		res := serve(handler, httptest.NewRequest(http.MethodHead, path, nil))
		if res.Code != want {
			t.Errorf("%s: status = %d, want %d", path, res.Code, want)
		}
		if got := res.Header().Get(headerContentType); got != contentTypeJSON {
			t.Errorf("%s: content type = %q", path, got)
		}
	}
}

// A probe is GET or HEAD on its exact path. Any other method there is
// refused like a request for any other path.
func TestProtectedRoutesRefuseUnsignedRequests(t *testing.T) {
	handler, _ := newTestServer(t)
	for _, path := range []string{"/v1/example", "/v1/does-not-exist", "/healthz", "/readyz"} {
		res := serve(handler, httptest.NewRequest("POST", path, strings.NewReader(`{}`)))
		if res.Code != http.StatusUnauthorized || !strings.Contains(res.Body.String(), string(backend.ErrorCodeMissingSignature)) {
			t.Errorf("%s: %d %s", path, res.Code, res.Body)
		}
	}
}

// A verified request for something this service does not serve is refused in
// the same JSON shape as every other refusal, never net/http's plain text.
func TestUnknownRoutesAndMethodsAnswerInJSON(t *testing.T) {
	for name, tc := range map[string]struct {
		method, path string
		status       int
		code, allow  string
	}{
		"an unknown path":   {http.MethodPost, "/v1/does-not-exist", http.StatusNotFound, codeNotFound, ""},
		"the root":          {http.MethodGet, "/", http.StatusNotFound, codeNotFound, ""},
		"a POST to healthz": {http.MethodPost, "/healthz", http.StatusNotFound, codeNotFound, ""},
		"a POST to readyz":  {http.MethodPost, "/readyz", http.StatusNotFound, codeNotFound, ""},
		"a method not held": {http.MethodGet, "/v1/example", http.StatusMethodNotAllowed, string(backend.ErrorCodeMethodNotAllowed), http.MethodPost},
		"another method":    {http.MethodDelete, "/v1/example", http.StatusMethodNotAllowed, string(backend.ErrorCodeMethodNotAllowed), http.MethodPost},
	} {
		handler, platform := newTestServer(t)
		req := httptest.NewRequest(tc.method, tc.path, nil)
		platform.Sign(req, backendtest.Member("org_1", "mem_1"))
		res := serve(handler, req)

		if res.Code != tc.status {
			t.Errorf("%s: status = %d, want %d: %s", name, res.Code, tc.status, res.Body)
		}
		var body map[string]string
		if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
			t.Errorf("%s: the body is not JSON: %s", name, res.Body)
			continue
		}
		if len(body) != 1 || body[fieldError] != tc.code {
			t.Errorf("%s: body = %v, want only %s", name, body, tc.code)
		}
		if got := res.Header().Get(headerContentType); got != contentTypeJSON {
			t.Errorf("%s: content type = %q", name, got)
		}
		if got := res.Header().Get(headerAllow); got != tc.allow {
			t.Errorf("%s: Allow = %q, want %q", name, got, tc.allow)
		}
		if _, reported := backendtest.HeaderUsage(res.Header()); reported {
			t.Errorf("%s: a refusal reported usage", name)
		}
	}
}

// Startup compares these with the routes the business declares, so the list
// must be exactly what the protected mux serves.
func TestServerListsItsProtectedRoutes(t *testing.T) {
	platform := backendtest.NewPlatform(t)
	server := NewServer(slog.New(slog.NewTextHandler(io.Discard, nil)), platform.Client())
	want := []backend.Route{{Method: http.MethodPost, Path: "/v1/example"}}
	if !slices.Equal(server.Routes, want) {
		t.Errorf("routes = %v, want %v", server.Routes, want)
	}
}

// A host calls the probes every few seconds; they are not in the request log.
func TestProbesStayOutOfTheRequestLog(t *testing.T) {
	platform := backendtest.NewPlatform(t)
	var logs bytes.Buffer
	handler := NewServer(slog.New(slog.NewJSONHandler(&logs, nil)), platform.Client())

	for _, path := range []string{"/healthz", "/readyz"} {
		serve(handler, httptest.NewRequest(http.MethodGet, path, nil))
	}
	if logs.Len() != 0 {
		t.Errorf("a probe was logged: %s", logs.String())
	}

	serve(handler, httptest.NewRequest(http.MethodPost, "/v1/example", strings.NewReader(`{}`)))
	if line := logs.String(); !strings.Contains(line, `"msg":"request"`) || !strings.Contains(line, `"path":"/v1/example"`) {
		t.Errorf("a protected request was not logged: %s", line)
	}
}

// The only body limit is the SDK's, the same one the gateway enforces.
func TestBodyLimitIsTheSDKs(t *testing.T) {
	handler, platform := newTestServer(t)
	large := `{"message":"Hi","padding":"` + strings.Repeat("x", 3<<20) + `"}`
	req := httptest.NewRequest(http.MethodPost, "/v1/example", strings.NewReader(large))
	platform.Sign(req, backendtest.Member("org_1", "mem_1"))
	if res := serve(handler, req); res.Code != http.StatusOK {
		t.Errorf("a 3 MiB body: status = %d, want 200", res.Code)
	}

	handler, platform = newTestServer(t)
	req = httptest.NewRequest(http.MethodPost, "/v1/example", strings.NewReader(strings.Repeat("x", backend.MaxBodyBytes+1)))
	platform.Sign(req, backendtest.Member("org_1", "mem_1"))
	res := serve(handler, req)
	var body map[string]string
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		t.Fatalf("the body is not JSON: %d %s", res.Code, res.Body)
	}
	if res.Code != http.StatusRequestEntityTooLarge || body[fieldError] != string(backend.ErrorCodeBodyTooLarge) {
		t.Errorf("a body over the limit: got %d %v, want 413 %s", res.Code, body, backend.ErrorCodeBodyTooLarge)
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
		"a JSON array":       {`["Hi"]`, member, 400, string(backend.ErrorCodeInvalidJSON)},
		"a JSON string":      {`"Hi"`, member, 400, string(backend.ErrorCodeInvalidJSON)},
		"a blank message":    {`{"message":"   "}`, member, 200, ""},
		"a null message":     {`{"message":null}`, member, 200, ""},
		"an unknown field":   {`{"message":"Hi","extra":true}`, member, 200, ""},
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

func TestExampleTrimsTheMessageAndDefaultsToHello(t *testing.T) {
	for body, want := range map[string]string{
		`{"message":"  Hi  "}`: "Hi",
		`{"message":"   "}`:    "Hello",
		`{"message":null}`:     "Hello",
		`{}`:                   "Hello",
		``:                     "Hello",
	} {
		handler, platform := newTestServer(t)
		req := httptest.NewRequest("POST", "/v1/example", strings.NewReader(body))
		platform.Sign(req, backendtest.Member("org_1", "mem_1"))
		res := serve(handler, req)
		var answer map[string]string
		if err := json.Unmarshal(res.Body.Bytes(), &answer); err != nil {
			t.Fatalf("%s: %d %s", body, res.Code, res.Body)
		}
		if res.Code != http.StatusOK || answer["message"] != want {
			t.Errorf("%s: got %d %q, want 200 %q", body, res.Code, answer["message"], want)
		}
	}
}

func TestReadyzSaysWhetherItIsReady(t *testing.T) {
	platform := backendtest.NewPlatform(t)
	fs := platform.Client()
	handler := NewServer(slog.New(slog.NewTextHandler(io.Discard, nil)), fs)

	if res := serve(handler, httptest.NewRequest("GET", "/readyz", nil)); strings.TrimSpace(res.Body.String()) != `{"ready":false,"error":"starting"}` {
		t.Errorf("before the configuration loads: %s", res.Body)
	}
	if res := serve(handler, httptest.NewRequest("GET", "/healthz", nil)); strings.TrimSpace(res.Body.String()) != `{"ok":true}` {
		t.Errorf("healthz: %s", res.Body)
	}
	if err := fs.Ready(t.Context()); err != nil {
		t.Fatal(err)
	}
	if res := serve(handler, httptest.NewRequest("GET", "/readyz", nil)); strings.TrimSpace(res.Body.String()) != `{"ready":true}` {
		t.Errorf("after the configuration loads: %s", res.Body)
	}
}

// answerWith stands in for a platform that answers every call the same way.
type answerWith struct {
	status int
	body   string
}

func (a answerWith) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{
		StatusCode: a.status,
		Header:     http.Header{headerContentType: {contentTypeJSON}},
		Body:       io.NopCloser(strings.NewReader(a.body)),
	}, nil
}

// unreachable stands in for a platform no call gets through to.
type unreachable struct{}

func (unreachable) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("dial tcp 10.0.0.1:443: connection refused")
}

// readyzBody is the whole body of GET /readyz, with its status.
func readyzBody(t *testing.T, handler http.Handler) (int, string) {
	t.Helper()
	res := serve(handler, httptest.NewRequest("GET", "/readyz", nil))
	return res.Code, strings.TrimSpace(res.Body.String())
}

// A not-ready answer names its cause with one word of a fixed set, and says
// nothing else: the probe is open, so the platform's message, with its ids
// and the key it names, stays in the logs.
func TestReadyzNamesWhyItIsNotReady(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	cases := map[string]struct {
		platform http.RoundTripper
		want     string
	}{
		"the platform refuses the secret key": {
			answerWith{http.StatusUnauthorized, `{"error":{"code":"unauthorized","message":"unknown key fsrt_live_abc"}}`},
			`{"ready":false,"error":"key_rejected"}`,
		},
		"the platform has no backend for the key": {
			answerWith{http.StatusConflict, `{"error":{"code":"no_backend","message":"no backend for biz_123"}}`},
			`{"ready":false,"error":"unavailable"}`,
		},
		"the platform cannot be reached": {unreachable{}, `{"ready":false,"error":"unavailable"}`},
	}
	for name, tc := range cases {
		platform := backendtest.NewPlatform(t, backendtest.InMemory())
		fs := platform.Client(backend.WithHTTPClient(&http.Client{Transport: tc.platform}))
		server := NewServer(logger, fs)

		if status, body := readyzBody(t, server); status != http.StatusServiceUnavailable || body != `{"ready":false,"error":"starting"}` {
			t.Errorf("%s, before the first attempt ends: %d %s", name, status, body)
		}
		err := fs.Ready(t.Context())
		if err == nil {
			t.Fatalf("%s: the configuration loaded", name)
		}
		server.Readiness.LoadFailed(err)
		if status, body := readyzBody(t, server); status != http.StatusServiceUnavailable || body != tc.want {
			t.Errorf("%s: %d %s, want 503 %s", name, status, body, tc.want)
		}
	}
}

// Once the process is told to stop, the probe says so, even while the SDK
// still has its configuration. /healthz keeps answering 200.
func TestReadyzSaysItIsStopping(t *testing.T) {
	platform := backendtest.NewPlatform(t)
	fs := platform.Client()
	server := NewServer(slog.New(slog.NewTextHandler(io.Discard, nil)), fs)
	if err := fs.Ready(t.Context()); err != nil {
		t.Fatal(err)
	}
	server.Readiness.Loaded()
	if status, body := readyzBody(t, server); status != http.StatusOK || body != `{"ready":true}` {
		t.Fatalf("while serving: %d %s", status, body)
	}

	server.Readiness.Stop()

	if status, body := readyzBody(t, server); status != http.StatusServiceUnavailable || body != `{"ready":false,"error":"stopping"}` {
		t.Errorf("while stopping: %d %s", status, body)
	}
	if res := serve(server, httptest.NewRequest("GET", "/healthz", nil)); res.Code != http.StatusOK {
		t.Errorf("healthz while stopping: %d, want 200", res.Code)
	}
}

// The words on the wire are a closed set, the same in every template.
func TestNotReadyCodes(t *testing.T) {
	keyRejected := &backend.Error{Code: backend.ErrorCodeInvalidToken, Status: http.StatusUnauthorized, Message: "rejected"}
	for name, tc := range map[string]struct {
		arrange func(*Readiness)
		want    NotReadyCode
	}{
		"no attempt has finished":        {func(*Readiness) {}, "starting"},
		"the key was rejected":           {func(r *Readiness) { r.LoadFailed(keyRejected) }, "key_rejected"},
		"any other SDK error":            {func(r *Readiness) { r.LoadFailed(&backend.Error{Code: backend.ErrorCodeJWKSUnavailable}) }, "unavailable"},
		"an error that is not the SDK's": {func(r *Readiness) { r.LoadFailed(context.DeadlineExceeded) }, "unavailable"},
		"not ready after it loaded":      {func(r *Readiness) { r.Loaded() }, "unavailable"},
		"stopping wins":                  {func(r *Readiness) { r.LoadFailed(keyRejected); r.Stop() }, "stopping"},
	} {
		readiness := NewReadiness()
		tc.arrange(readiness)
		if code, notReady := readiness.NotReady(false); !notReady || code != tc.want {
			t.Errorf("%s: %q (not ready: %v), want %q", name, code, notReady, tc.want)
		}
	}
	loaded := NewReadiness()
	loaded.Loaded()
	if code, notReady := loaded.NotReady(true); notReady {
		t.Errorf("ready, yet not ready with %q", code)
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
