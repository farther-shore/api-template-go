package api

import (
	"log/slog"
	"net/http"

	backend "github.com/farther-shore/backend-go"
)

// routeTable registers the protected routes and remembers them. An
// http.ServeMux cannot list its routes, and startup compares the ones this
// service serves with the ones the business declares.
type routeTable struct {
	mux    *http.ServeMux
	routes []backend.Route
}

// handle registers one protected route. The path is a net/http pattern
// without its method, such as /v1/reports/{id}.
func (t *routeTable) handle(method, path string, handler http.Handler) {
	t.mux.Handle(method+" "+path, handler)
	t.routes = append(t.routes, backend.Route{Method: method, Path: path})
}

// addRoutes is the one place every route is declared. It returns the
// protected ones.
//
// Routes under protected only ever see requests the Farther Shore gateway
// signed. /healthz and /readyz are outside it, so the host can probe the
// service directly. They are outside the request log as well: a host calls
// them every few seconds.
func addRoutes(mux *http.ServeMux, logger *slog.Logger, fs *backend.Client, readiness *Readiness) []backend.Route {
	mux.Handle("GET /healthz", handleHealthz())
	mux.Handle("GET /readyz", handleReadyz(fs, readiness))

	protected := &routeTable{mux: http.NewServeMux()}
	protected.handle(http.MethodPost, "/v1/example", fs.Handler(handleExample()))
	mux.Handle("/", logRequests(logger, fs.Middleware(jsonErrors(protected.mux))))
	return protected.routes
}
