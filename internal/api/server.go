// Package api is the service's HTTP layer: routing, request and response
// shapes, and the translation between HTTP and the domain packages.
package api

import (
	"log/slog"
	"net/http"

	backend "github.com/farther-shore/backend-go"
)

// NewServer returns the service's HTTP handler. Everything it needs is passed
// in, so a test can build one without a network.
func NewServer(logger *slog.Logger, fs *backend.Client) http.Handler {
	mux := http.NewServeMux()
	addRoutes(mux, logger, fs)

	var handler http.Handler = mux
	handler = logRequests(logger, handler)
	handler = recoverPanics(logger, handler)
	return handler
}
