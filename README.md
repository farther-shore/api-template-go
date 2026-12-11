# Farther Shore API template for Go

> **⚠️ Currently broken — not suitable for production use yet.**

[![Build Status](https://github.com/farther-shore/api-template-go/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/farther-shore/api-template-go/actions/workflows/ci.yml?query=branch%3Amain)

A starter backend for a [Farther Shore](https://farthershore.com) business,
written in Go with the standard library's `net/http` and the
[Farther Shore backend SDK](https://github.com/farther-shore/backend-go).

It runs on your own host. Farther Shore's gateway sits in front of it: the
gateway authenticates your customers, enforces their plans, and forwards each
request to this service with a signature. This service verifies the signature,
does the work, and reports what the request used.

## What is in the box

```
cmd/api/
  main.go          Calls run and exits. Nothing else.
  run.go           The whole program: config, logging, the SDK client, the server, shutdown.
  run_test.go      Starts the real program on a port and sends it a signed request.
internal/
  config/          Reads and validates the environment, reporting every problem at once.
  api/
    server.go      Builds the HTTP handler from its dependencies.
    routes.go      Every route, in one place.
    handlers.go    One function per route.
    json.go        Request decoding, response encoding and the error shape.
    middleware.go  Request logging and panic recovery.
  example/         Business logic. Knows nothing about HTTP or Farther Shore.
Dockerfile         A small, non-root production image.
```

The layout follows how well-regarded Go services are built: a thin `main` that
calls a testable `run`, dependencies passed in rather than held in globals,
routes declared in one file, and business logic in a package with no HTTP in
it. Add your own packages beside `internal/example` and keep `internal/api` as
the only place that speaks HTTP.

## Requirements

- Go 1.24 or later
- A Farther Shore business and its secret key

## Run it locally

```sh
export FS_SECRET_KEY=fsrt_test_...
go run ./cmd/api
```

To build and run a binary, keep the output in `bin/`:

```sh
go build -o bin/api ./cmd/api
./bin/api
```

The server listens on `PORT`, which defaults to `3000`.

```sh
curl localhost:3000/healthz
# {"ok":true}

curl -X POST localhost:3000/v1/example
# {"error":"missing_signature"}
```

The second request is refused on purpose. Every route except `/healthz` only
accepts requests the gateway signed; there is no setting that turns this off.
Use the tests to exercise protected routes locally.

## Test it

```sh
go test ./...
```

`backendtest` stands in for Farther Shore. It signs requests the way the
gateway does and shows you the usage your handler reported:

```go
handler, platform := newTestServer(t)

req := httptest.NewRequest("POST", "/v1/example", strings.NewReader(`{"message":"Hi"}`))
platform.Sign(req, backendtest.Member("org_1", "mem_1"))

res := serve(handler, req)
usage, _ := backendtest.HeaderUsage(res.Header())
```

The layout is kept honest by lint rules in `.golangci.yml`, run in CI:

```sh
go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0 run ./...
```

They refuse a domain package that imports `net/http` or the SDK, a handler
that reads the environment, and logging that bypasses `slog`. Change the rules
when your service outgrows them; they are yours.

There are three levels of test, and each is fast:

- `internal/example` tests the business logic with plain function calls.
- `internal/api` tests each route against the real handler, with no network.
- `cmd/api` starts the whole program on a port, the way your host will.

## Add a route

1. Put the logic in a domain package, with no HTTP in it.
2. Write a handler in `internal/api/handlers.go` that decodes the request, calls
   the logic, reports usage and encodes the response.
3. Declare the route in `internal/api/routes.go`.

```go
// routes.go
protected.Handle("POST /v1/reports", fs.Handler(handleCreateReport(reports), backend.WithPermission("reports:write")))

// handlers.go
func handleCreateReport(reports *reports.Service) backend.HandlerFunc {
	type request struct {
		Rows int64 `json:"rows"`
	}
	return func(fsc *backend.Context, w http.ResponseWriter, r *http.Request) error {
		input, err := decode[request](r)
		if err != nil {
			return err
		}
		report, err := reports.Create(r.Context(), fsc.Principal.OrgID, input.Rows)
		if err != nil {
			return err
		}
		usage := backend.Usage{Meter: "report_rows", Values: map[string]int64{"rows": input.Rows}}
		if _, err := fsc.Report(r.Context(), usage); err != nil {
			return err
		}
		encode(w, http.StatusCreated, report)
		return nil
	}
}
```

`fs` is the SDK client and `fsc` the verified request. `fs.Handler` runs the
handler only for a verified request that carries a caller, and turns an error
you return into the right response: an SDK error with its status and code, a
malformed body as `400 invalid_json`, anything else as `500 internal_error`. Declare the
route and its meter in your business's `business/` folder as well: the gateway
only forwards routes the business declares.

## Deploy

Build and run the image on any container host:

```sh
docker build -t my-business-api .
docker run -p 3000:3000 --env FS_SECRET_KEY my-business-api
```

`--env FS_SECRET_KEY` with no value passes the variable through from your
shell, so the key never appears in the command line or your shell history. On a
managed host, set it in the host's secret store instead. Never commit the key
or keep it in a file in the repository.

Then point your business at the service:

```sh
farthershore backends list <business>
farthershore backends bind <business> <backend> --for all --origin https://<your-host>
```

On startup the service opens its port first and then loads its Farther Shore
configuration. If the secret key is rejected, `/healthz` still answers, so your
host can tell a misconfigured service from a crashed one, and every other route
refuses requests. The reason is in the logs.

On `SIGTERM` the service stops taking new requests, lets in-flight ones finish,
and waits for any usage still being delivered before it exits.

### One server or many replicas

The service is the same in both shapes. It keeps no state on disk or in
memory that another copy would need, so you can run one large instance or
many small ones behind a load balancer.

On Kubernetes:

```yaml
containers:
  - name: api
    image: my-business-api
    ports: [{ containerPort: 3000 }]
    env:
      - name: FS_SECRET_KEY
        valueFrom: { secretKeyRef: { name: farther-shore, key: secret-key } }
    livenessProbe: { httpGet: { path: /healthz, port: 3000 } }
    readinessProbe: { httpGet: { path: /readyz, port: 3000 } }
terminationGracePeriodSeconds: 30
```

- `/healthz` answers as soon as the process is up. `/readyz` answers `200`
  only once the Farther Shore configuration has loaded, so a replica with a
  bad key is never sent traffic.
- Keep `terminationGracePeriodSeconds` above `SHUTDOWN_TIMEOUT` (20 seconds by
  default), so in-flight requests and usage still being delivered can finish.
- With more than one replica, share replay protection between them; see
  [Concurrency and deployment](https://github.com/farther-shore/backend-go#concurrency-and-deployment)
  in the SDK's README.

## One database per environment

This service can serve production and every preview environment with one
secret key. `fsc.Environment` on each verified request, and
`event.Environment` on each webhook event, say which one it is: the slug, the
git branch when one is known, and whether it is production.

When you add a database, give each preview its own database or database
branch and choose the connection per request, in a package beside
`internal/example`. Keep the connection strings in your host's secrets, keyed
by environment slug, or by branch name for database branches that follow git.
An environment with no connection string should be an error, never a fallback
to production. The
[SDK's README](https://github.com/farther-shore/backend-go#environments)
explains the rules.

## Configuration

The service reads its settings from the environment in one place,
`internal/config`, and passes them to the SDK in code. The SDK itself reads
nothing else from the environment, and logs through the service's own `slog`
logger.

| Variable           | Required | Default   | Purpose                                                      |
| ------------------ | -------- | --------- | ------------------------------------------------------------ |
| `FS_SECRET_KEY`    | Yes      |           | Your business's secret key. Starts with `fsrt_`.             |
| `PORT`             | No       | `3000`    | The port to listen on.                                       |
| `INSTANCE_ID`      | No       | host name | Names this replica in the health status it reports.          |
| `LOG_LEVEL`        | No       | `info`    | `debug`, `info`, `warn` or `error`. Logs are JSON on stderr. |
| `SHUTDOWN_TIMEOUT` | No       | `20s`     | How long in-flight requests get to finish on shutdown.       |
| `FS_CORE_URL`      | No       |           | Set only to test against a non-production Farther Shore API. |

## Using Gin or Fiber

This template uses `net/http` so it has no dependencies beyond the SDK. The SDK
has adapters for both frameworks; see the
[backend SDK README](https://github.com/farther-shore/backend-go#frameworks).

## Learn more

- [Backend SDK reference](https://pkg.go.dev/github.com/farther-shore/backend-go)
- [Farther Shore documentation](https://docs.farthershore.com)
