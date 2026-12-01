package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
)

func encode(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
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
	encode(w, status, map[string]string{"error": code, "message": message})
	return nil
}
