package api

import (
	"errors"
	"log/slog"
	"net/http"
	"time"

	backend "github.com/farther-shore/backend-go"
)

// errPanicked stands for a handler that panicked. It is answered like any
// error that is not the SDK's own: 500 internal_error, with nothing about
// the panic sent to the caller.
var errPanicked = errors.New("handler panicked")

// statusRecorder remembers the response status for the request log. It keeps
// http.Flusher and friends reachable through Unwrap.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(status int) {
	if r.status == 0 {
		r.status = status
	}
	r.ResponseWriter.WriteHeader(status)
}

func (r *statusRecorder) Write(data []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	return r.ResponseWriter.Write(data)
}

func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// logRequests writes one line per request. It wraps the protected routes
// only, so the host's probes are not logged.
func logRequests(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		recorder := &statusRecorder{ResponseWriter: w}
		next.ServeHTTP(recorder, r)
		logger.InfoContext(r.Context(), "request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", recorder.status,
			"duration_ms", time.Since(started).Milliseconds(),
		)
	})
}

func recoverPanics(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() { //nolint:contextcheck // the request's context is passed to the one call that takes it
			recovered := recover()
			if recovered == nil {
				return
			}
			if err, ok := recovered.(error); ok && errors.Is(err, http.ErrAbortHandler) {
				// net/http's own signal to drop the connection without logging.
				panic(http.ErrAbortHandler) //nolint:forbidigo // passed on, not raised here
			}
			logger.ErrorContext(r.Context(), "panic", "error", recovered, "path", r.URL.Path)
			status, body := backend.ErrorResponse(errPanicked)
			encode(w, status, body)
		}()
		next.ServeHTTP(w, r)
	})
}
