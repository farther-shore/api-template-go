package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	backend "github.com/farther-shore/backend-go"
)

const (
	headerAllow       = "Allow"
	headerContentType = "Content-Type"
	contentTypeJSON   = "application/json; charset=utf-8"
	// fieldError and fieldMessage are the keys of an error answer, the same
	// shape the Farther Shore SDK answers its own refusals with.
	fieldError   = "error"
	fieldMessage = "message"
)

func encode(w http.ResponseWriter, status int, body any) {
	w.Header().Set(headerContentType, contentTypeJSON)
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// decode reads a JSON request body into T. An empty body decodes to the zero
// value; a malformed one returns an error the Farther Shore handler wrapper
// answers with 400.
func decode[T any](r *http.Request) (T, error) {
	var value T
	if err := json.NewDecoder(r.Body).Decode(&value); err != nil && !errors.Is(err, io.EOF) {
		return value, err
	}
	return value, nil
}

// refuse answers with the error shape the Farther Shore SDK uses for its own
// refusals, so callers handle one shape: {"error": "<code>", "message": "..."}.
func refuse(w http.ResponseWriter, status int, code, message string) error {
	encode(w, status, map[string]string{fieldError: code, fieldMessage: message})
	return nil
}

// statusProbe records the status and headers a handler answers with, and
// drops the body.
type statusProbe struct {
	header http.Header
	status int
}

func (p *statusProbe) Header() http.Header { return p.header }

func (p *statusProbe) WriteHeader(status int) {
	if p.status == 0 {
		p.status = status
	}
}

func (p *statusProbe) Write(data []byte) (int, error) {
	if p.status == 0 {
		p.status = http.StatusOK
	}
	return len(data), nil
}

// jsonErrors answers a path no route serves with 404 not_found, and a method
// a route does not take with 405 method_not_allowed, in the error shape of
// every other refusal instead of net/http's plain text. The mux still decides
// which it is, and names the methods the route does take.
func jsonErrors(mux *http.ServeMux) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		unmatched, pattern := mux.Handler(r)
		if pattern != "" {
			mux.ServeHTTP(w, r)
			return
		}
		probe := &statusProbe{header: http.Header{}}
		unmatched.ServeHTTP(probe, r)
		switch probe.status {
		case http.StatusMethodNotAllowed:
			w.Header().Set(headerAllow, probe.header.Get(headerAllow))
			encode(w, http.StatusMethodNotAllowed, map[string]string{fieldError: string(backend.ErrorCodeMethodNotAllowed)})
		case http.StatusNotFound:
			encode(w, http.StatusNotFound, map[string]string{fieldError: codeNotFound})
		default:
			// A redirect to the path's canonical form, which is net/http's to answer.
			unmatched.ServeHTTP(w, r)
		}
	})
}
