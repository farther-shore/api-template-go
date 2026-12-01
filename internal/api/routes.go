package api

import (
	"log/slog"
	"net/http"

	backend "github.com/farther-shore/backend-go"
)

// addRoutes is the one place every route is declared.
//
// Routes under protected only ever see requests the Farther Shore gateway
// signed. /healthz and /readyz are outside it, so the host can probe the
// service directly.
func addRoutes(mux *http.ServeMux, logger *slog.Logger, fs *backend.Client) {
	mux.Handle("GET /healthz", handleHealthz())
	mux.Handle("GET /readyz", handleReadyz(fs))

	protected := http.NewServeMux()
	protected.Handle("POST /v1/example", fs.Handler(handleExample(logger)))
	mux.Handle("/", fs.Middleware(protected))
}
