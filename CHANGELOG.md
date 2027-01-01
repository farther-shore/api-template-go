# Changelog

## [Unreleased]

## [0.5.3] - 2027-01-01

- A missing `FS_SECRET_KEY` is answered with the command that creates one, `farthershore backends keys create <business> --for all`. A business has no secret key until one is created.

## [0.5.2] - 2026-12-29

- Use backend-go 0.6.1.

## [0.5.1] - 2026-12-28

- Use backend-go 0.6.0, which can record analytics events with `Track`.

## [0.5.0] - 2026-12-25

This version behaves the same as the Node, Python and Rust templates.

- A verified request for a path the service does not serve is answered `404 {"error":"not_found"}`, and one with a method the route does not take `405 {"error":"method_not_allowed"}` with an `Allow` header. Both were plain text.
- Startup compares the protected routes with the ones the business declares and logs the result as `routes_in_sync`. Declare a route with `protected.handle` in `internal/api/routes.go`, which registers it and lists it for that comparison.
- `GET /healthz` and `GET /readyz` are no longer written to the request log.
- `GET /readyz` says why it is not ready: `503 {"ready":false,"error":"<code>"}`, where the code is `starting`, `key_rejected`, `unavailable` or `stopping`. It was a bare `503 {"ready":false}`. The answer carries nothing else; the reason in full is in the logs. `200 {"ready":true}` is unchanged. Once the process is told to stop, `/readyz` answers `503` with `stopping`; it used to keep answering `200`. `internal/api/readiness.go` holds the four words, and `api.Server` has a `Readiness` that `cmd/api/run.go` tells how startup and shutdown go.
- **Breaking:** `FS_SECRET_KEY` must start with `fsrt_live_` or `fsrt_test_`. Any key starting with `fsrt_` used to pass `internal/config` and be refused later by the SDK.
- A missing `FS_SECRET_KEY` is reported as `FS_SECRET_KEY is not set`, now followed by what to do about it, in the words the other templates use. A value of only spaces counts as not set.
- The example handler no longer writes its own `greeted` log line; the request log already has one line per request.
- A request body may be up to 10 MiB, the SDK's limit; a larger one is answered `413 {"error":"body_too_large"}`. This is unchanged and now tested.
- On a stop signal the last two seconds of `SHUTDOWN_TIMEOUT_SECONDS` are kept for usage that is still being delivered. This is unchanged.
- Add `.env.example` and this changelog.
- Several configuration problems are written one to a line on stderr, each after the service's name. Only the first line had the name.
- `FS_BACKEND` without `FS_ENVIRONMENT` is reported as `FS_BACKEND is set but FS_ENVIRONMENT is not. Set FS_ENVIRONMENT to production or to the name of a preview environment, or unset FS_BACKEND`, the sentence every template uses. It ended `set both to serve one deployment, or neither`.
