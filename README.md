# Farther Shore API template for Go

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
    readiness.go   Why GET /readyz is not ready: the four words it can say.
    json.go        Request decoding, response encoding and the error shape.
    middleware.go  Request logging and panic recovery.
  example/         Business logic. Knows nothing about HTTP or Farther Shore.
Dockerfile         A small, non-root production image.
.env.example       Every variable the service reads, for local development.
CHANGELOG.md       What changed in each version of this template.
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

The second request is refused on purpose. Every route except the two probes,
`/healthz` and `/readyz`, only accepts requests the gateway signed; there is
no setting that turns this off. Use the tests to exercise protected routes
locally.

## The routes

| Route              | What it answers                                                                                                                                                      |
| ------------------ | -------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `GET /healthz`     | Always `200 {"ok":true}` while the process runs. Use it as the liveness check.                                                                                       |
| `GET /readyz`      | `200 {"ready":true}` once the SDK has loaded its configuration, `503 {"ready":false,"error":"<code>"}` until then and while stopping. Use it as the readiness check. |
| `POST /v1/example` | For a signed-in member only. Answers `{"message","memberId","org","planId"}` and reports one `example_units`. Replace it with your own.                              |

A `/readyz` that is not ready says why with one word, and nothing else: the
probe is open, so the detail stays in the logs.

| `error`        | What it means                                                                                                                                          | What to do                                                          |
| -------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------- |
| `starting`     | The first attempt to load the configuration has not finished.                                                                                          | Wait a few seconds and ask again.                                   |
| `key_rejected` | The platform refused `FS_SECRET_KEY`.                                                                                                                  | Set this business's secret key on the host and restart the service. |
| `unavailable`  | The configuration did not load for another reason: the platform could not be reached, or it has no backend for this key yet. The service keeps trying. | Read the service's log, which has the platform's code and message.  |
| `stopping`     | The service was told to stop and is finishing the requests it has.                                                                                     | Nothing. Ask the replica that replaces it.                          |

`farthershore backends check <business>` reads the word and says what to do.

`POST /v1/example` takes an optional JSON object with an optional string
`message`. The message is trimmed; without one, or with a blank one, the
greeting is `Hello`. Fields it does not know are ignored. A body that is not
that JSON is answered `400 {"error":"invalid_json"}`, a service account
`403 {"error":"member_subject_required"}`, a message over 280 characters
`422 {"error":"message_too_long","message":"..."}`, and a failure in the
handler `500 {"error":"internal_error"}`. Usage is reported only for a request
that is answered `200`.

A verified request for a path the service does not serve is answered
`404 {"error":"not_found"}`, and one with a method the route does not take
`405 {"error":"method_not_allowed"}` with an `Allow` header. A request body
may be up to 10 MiB, the limit the gateway enforces; a larger one is answered
`413 {"error":"body_too_large"}`. The two probes are not written to the
request log.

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
3. Declare the route in `internal/api/routes.go`, with `protected.handle`.
   That registers it and adds it to the list startup compares with your
   business.

```go
// routes.go
protected.handle(http.MethodPost, "/v1/reports", fs.Handler(handleCreateReport(reports), backend.WithPermission("reports:write")))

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
configuration in the background, trying again until it succeeds. If the secret
key is rejected or the platform cannot be reached, `/healthz` still answers, so
your host can tell a misconfigured service from a crashed one, `/readyz`
answers `503` with the cause in one word, and every other route refuses
requests. The reason in full is in the logs.

```sh
farthershore backends check <business>   # names why the deployed backend is not ready: bound, reachable, /readyz, signed event accepted
```

Once the configuration has loaded, the service compares the routes it serves
with the ones your business declares and logs the result as `routes_in_sync`.
A difference is reported to Farther Shore; it never stops the service.

On `SIGTERM` or `SIGINT` the service stops taking new requests, lets in-flight
ones finish, and waits for any usage still being delivered before it exits,
all inside `SHUTDOWN_TIMEOUT_SECONDS`. The last two seconds of that time are
kept for usage.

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
- Keep `terminationGracePeriodSeconds` above `SHUTDOWN_TIMEOUT_SECONDS` (20
  by default), so in-flight requests and usage still being delivered can
  finish.
- With more than one replica, share replay protection between them; see
  [Concurrency and deployment](https://github.com/farther-shore/backend-go#concurrency-and-deployment)
  in the SDK's README.

## One database per environment

This service can run in two ways with the same secret key:

- **One process per deployment.** Set `FS_BACKEND` to the backend's slug and
  `FS_ENVIRONMENT` to `production` or a preview's name. The process then
  refuses requests and webhooks for anything else, so give it that
  environment's database and no other.
- **One process for everything the key serves.** Leave both unset, and choose
  the database on each request.

In a shared process, `fsc.Environment` on each verified request, and
`event.Environment` on each webhook event, say which one it is: the slug, the
git branch when one is known, and whether it is production.

When you add a database to a shared process, give each preview its own database or database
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

| Variable                   | Required | Default | Purpose                                                                                        |
| -------------------------- | -------- | ------- | ---------------------------------------------------------------------------------------------- |
| `FS_SECRET_KEY`            | Yes      |         | Your business's secret key. It must start with `fsrt_live_` or `fsrt_test_`.                   |
| `FS_BACKEND`               | No       |         | The one backend this process serves. Needs `FS_ENVIRONMENT`.                                   |
| `FS_ENVIRONMENT`           | No       |         | The one environment it serves: `production` or a preview.                                      |
| `HOST`                     | No       |         | The one interface to listen on, such as `127.0.0.1` behind a private tunnel. Unset: every one. |
| `PORT`                     | No       | `3000`  | The port to listen on. `0` asks for any free port.                                             |
| `HOSTNAME`                 | No       |         | Names this replica in the health status it reports. Most hosts set it.                         |
| `LOG_LEVEL`                | No       | `info`  | `debug`, `info`, `warn` or `error`. Logs are JSON on stderr.                                   |
| `SHUTDOWN_TIMEOUT_SECONDS` | No       | `20`    | The whole time from a stop signal to exit: requests finish, then their usage is delivered.     |
| `FS_CORE_URL`              | No       |         | Set only to test against a non-production Farther Shore API.                                   |

A problem with any of these stops the service before it listens, with every
problem named at once: one line each on stderr, the service's name and then a
sentence such as `PORT "http" is not a port number`, and a non-zero exit. Copy `.env.example` for local development. The service
reads its environment only; load the file with your shell or your process
manager.

## Using another router or framework

This template uses `net/http` so it has no dependencies beyond the SDK. The SDK
has adapters for Gin and Fiber and recipes for chi, gorilla/mux and Echo; see
the [backend SDK README](https://github.com/farther-shore/backend-go#frameworks).

## Hosts that stop after each response

On a function platform, or a container platform that only gives you CPU while
a request is being served, nothing may be left running once the response is
sent. The template's handlers report usage before they respond, which is
safe as it is. If you add a streamed response, end its meter before the
handler returns, as the
[backend SDK README](https://github.com/farther-shore/backend-go#functions-and-per-request-hosts)
describes.

## Learn more

- [Backend SDK reference](https://pkg.go.dev/github.com/farther-shore/backend-go)
- [Farther Shore documentation](https://docs.farthershore.com)
