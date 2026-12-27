// Package api is the service's HTTP layer: routing, request and response
// shapes, and the translation between HTTP and the domain packages.
package api

import (
	"log/slog"
	"net/http"

	backend "github.com/farther-shore/backend-go"
)

// Server is the service's HTTP handler, with the protected routes it serves.
type Server struct {
	http.Handler
	// Routes are the routes behind the Farther Shore middleware. Startup
	// compares them with the routes the business declares.
	Routes []backend.Route
	// Readiness is what startup and shutdown tell GET /readyz, so a
	// not-ready answer can name its cause.
	Readiness *Readiness
}

// NewServer returns the service's HTTP handler. Everything it needs is passed
// in, so a test can build one without a network.
func NewServer(logger *slog.Logger, fs *backend.Client) *Server {
	mux := http.NewServeMux()
	readiness := NewReadiness()
	routes := addRoutes(mux, logger, fs, readiness)
	return &Server{Handler: recoverPanics(logger, mux), Routes: routes, Readiness: readiness}
}
