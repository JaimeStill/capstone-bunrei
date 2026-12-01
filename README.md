# Bunrei

capstone.data-intelligence's processing service: files and records in; metadata, extracted
text, inferences, chunks, and embeddings out as ordered events closed by a manifest. It never
knows its caller.

Generated from [go-web-sdk-template](https://github.com/standards-lab/go-web-sdk-template). The
capstone's architecture is in the coordinator, `standards-lab/context/data-intelligence.md`; this
repository's working context is [`context/README.md`](context/README.md).

## Getting started

[mise](https://mise.jdx.dev/) provisions the toolchain and runs the tasks:

```sh
mise trust && mise install
mise run serve
```

The service logs `server ready` on `localhost:8080` (the `local` overlay binds loopback and runs
debug logging). From a second shell:

```sh
curl localhost:8080/healthz   # 200 {"status":"ok"}
curl localhost:8080/readyz    # 200 {"status":"ready","checks":[...]}
```

Ctrl-C drains in-flight requests and exits with `server stopped`.

## Tasks

Each task wraps a plain command, so the repository works without mise. The multi-line tasks are
file tasks in [`mise-tasks/`](mise-tasks/). An agent (`MISE_ENV=agent`) also has `test`,
`vet`, `lint`, and a `check:<step>` task for each step script in `scripts/check/`:

| Task | Command | What it does |
|------|---------|--------------|
| `mise run check` | build, vet, `gofmt -l`, `go fix -diff`, `go mod tidy -diff`, `go test -race`, `golangci-lint run`, `lint-context`, `lint-references`, `scripts/check/secrets.sh` | The one read-only check, as CI runs it, through the step scripts in `scripts/check/`; the context and reference lints also run at the git top level when the project is nested |
| `mise run currency` | `bash scripts/currency.sh` | Report requirements, Go version, tools, action and Dockerfile pins behind their latest |
| `mise run upgrade` | `go mod edit -go=<current minor> -toolchain=none`, `go get <direct>@latest`, `go mod tidy`, `mise upgrade --bump --local`, then the Dockerfile's pins | Upgrade the go directive, requirements, tools, and the root Dockerfile's pins, rewriting `go.mod`, `mise.toml`, and `Dockerfile` |
| `mise run build` | `go build -o bin/ ./...` | Build the commands into the git-ignored `bin/` |
| `mise run serve` | `go run ./cmd/server` | Run the service locally, with the gateway key ([Secrets](#secrets)) |
| `mise run integration` | `docker compose up -d --wait --build`, then `go test -race -count=1 -tags integration ./integration/` | Run the integration tier against the built service on the isolated compose stack, then tear the stack down |
| `mise run image:build` | `docker buildx build --load -t capstone-bunrei:local .` | Build the [service image](docs/image.md) for this host's platform |
| `mise run image` | `mise run image:build`, then as `integration` with `-tags image` | Run the image tier against the built image on an isolated compose stack, then tear it down |
| `mise run test:live` | `go test -race -count=1 -v -tags live -run '^TestLive' ./integration/` | Run the live tier against the real model gateway, with the gateway key ([Secrets](#secrets)) |
| `mise run fmt` | `gofmt -w .` | Format the source |
| `mise run tidy` | `go mod tidy` | Reconcile module requirements |

## Testing

Bunrei has four test tiers. The unit tier is hermetic and runs on every pull request:
`go test -race ./...`, touching no service, network, or disk. The integration tier is the
`integration` package: an untagged harness that builds `cmd/server` once, runs it as a subprocess
configured by `BUNREI_*` variables on a port it reserved, and drives it through its HTTP surface,
over go-core's `process/processtest` and go-web-sdk's `webtest`. Where a capability has no route,
the harness composes the service's own nodes in the test process, and a test opens its own
PostgreSQL pool or NATS connection to read beneath the API. Under the `integration` build tag, the
suite asserts the service's behavior through its API. It runs on merge to main and on demand, below
the per-PR rate by design; a release is cut only from a main whose run has passed.

The live tier, under the `live` build tag in the same package, resolves the base configuration's
starting profile against the real model gateway and embeds one text under the gateway key. It
skips without `AI_GATEWAY_TOKEN`, and no CI job runs it; `mise run test:live` runs it with the
key ([Secrets](docs/secrets.md)).

The image tier, under the `image` tag, runs the [service image](docs/image.md#the-image-tier) on
the compose stack; CI runs it on push to main and on demand.

Tests are black-box: golangci-lint's `testpackage` keeps every test in its package's `_test`
package. A package's unit tests live in `<pkg>/test/`, and `internal/app`'s fixtures in the internal
[`apptest`](internal/app/apptest/doc.go) package. The one white-box file, `export_test.go`, stays
beside the source and exports only a clock or probe hook. `cmd/server` has no unit tests; the
integration tier runs it (`architecture/standards/go-elemental/principles/tests-and-docs.md`).

The suite asserts the baseline (boot, both probes, the drain, and, through `integration.Run`, a bad
`BUNREI_*` value failing the configuration load) and, beside it, each built capability: the schema's
tables, the content and input stores' round-trips, the provisioned streams, the job root over NATS,
and a sweep pass deleting an aged object. The suite runs on Bunrei's compose stack (NATS,
PostgreSQL, and SeaweedFS), which `mise run integration` boots as an isolated compose project and
tears down with its volumes on exit; [The test stack](compose/README.md) describes it.

## Configuration

Configuration layers in a fixed precedence, later sources winning:

1. `config.json` — the base file, every default; `jobs.work_dir` has none.
2. `config.<BUNREI_ENV>.json` — the environment overlay; `mise.toml` sets `BUNREI_ENV=local`, which
   activates the committed `config.local.json`: the loopback host, debug logging, the addresses of
   the capstone's development stack (NATS on 4226, `postgres-bunrei` on 5439, and the SeaweedFS
   S3 gateway on 8335), `tmp/work` as the `jobs` block's `work_dir`, and the `office` and
   `onenote` routes excluded, whose tools mise doesn't install.
3. `secrets.json`, `secrets.<BUNREI_ENV>.json` — gitignored secret layers, holding the database
   password and the storage key; `secrets.example.json` shows their shape.
4. `BUNREI_*` environment variables — the final override, each named for its block and key:
   - `BUNREI_LOG_LEVEL`, `BUNREI_LOG_FORMAT`
   - `BUNREI_SERVER_HOST`, `BUNREI_SERVER_PORT`, the four server timeout variables, and
     `BUNREI_SERVER_TRANSFER_RATE`
   - `BUNREI_DATABASE_*`: go-database's PostgreSQL connection (`database`)
   - `BUNREI_STORAGE_*`: go-storage's S3 connection (`storage`), whose container is the bucket
     Bunrei ensures at startup
   - `BUNREI_MESSAGING_SOURCE`, `BUNREI_MESSAGING_RELAY_POLL`, `BUNREI_MESSAGING_RELAY_TIMEOUT`:
     go-messaging's `messaging` block, whose source is `bunrei`
   - `BUNREI_NATS_*`, `BUNREI_NATS_QUEUE_*`: go-messaging's NATS broker for the BUNREI_JOBS stream
     (`nats`), and its work queue for the BUNREI_WORK stream (`nats_queue`), each with its own URL
     and owning its stream
   - `BUNREI_OBJECTS_CONTENT_PREFIX`, `BUNREI_OBJECTS_INPUT_PREFIX`,
     `BUNREI_OBJECTS_UPLOAD_PREFIX`, `BUNREI_OBJECTS_RENEW_AGE`
   - `BUNREI_SUBMISSIONS_DOCUMENT_LIMIT`, `BUNREI_SUBMISSIONS_RETENTION`
   - `BUNREI_UPLOADS_LIFETIME`, `BUNREI_UPLOADS_CHUNK_SIZE`
   - `BUNREI_SWEEP_INTERVAL`, `BUNREI_SWEEP_BATCH`, and `BUNREI_SWEEP_<KEY>_AGE` for `outbox`,
     `inbox`, `index`, `content`, and `input`
   - `BUNREI_READS_DEFAULT_SIZE`, `BUNREI_READS_MAX_SIZE`
   - `BUNREI_GATEWAY_*`, `BUNREI_BOUNDS_*`, `BUNREI_PROFILES`, `BUNREI_DOCPROC_<KEY>`,
     `BUNREI_JOBS_*` ([Service configuration](docs/configuration.md))
   - `BUNREI_SHUTDOWN_TIMEOUT`

Bunrei owns nine blocks besides `reads`: `objects`, `submissions`, `uploads`, and `sweep` for
its objects and records, `gateway`, `bounds`, and `profiles` for processing, and `docproc` and
`jobs` for running jobs.
[Service configuration](docs/configuration.md) describes each. The gateway's token is read only
from `AI_GATEWAY_TOKEN` ([Secrets](#secrets)).

Every file is optional — a deployment can run on the base file and environment variables alone,
or on environment variables only. Each file present decodes strictly: a key the `Config` types do
not declare fails the load.

## Secrets

[Secrets](docs/secrets.md) covers the age-encrypted [`fnox.toml`](fnox.toml), whose gateway key
`serve` passes to the service as `AI_GATEWAY_TOKEN`, and how to get a key of your own.

## The client module

Bunrei serves its Commands, its Queries, its resumable upload, and its
[prompt overrides](docs/prompt-overrides.md) under `/api`. The nested
`client` module, `github.com/JaimeStill/capstone-bunrei/client`, is that protocol in Go; its
[package documentation](client/doc.go) lists every method and its route.

The module is released by tag, `client/v0.1.0` and on, with its own
[changelog](client/CHANGELOG.md). A caller such as Mikoshi imports the published version:

```sh
go get github.com/JaimeStill/capstone-bunrei/client@v0.4.0
```

```go
c, err := client.New("http://bunrei:8080/api", &http.Client{Timeout: 30 * time.Second})
if err != nil {
	return err
}
job, err := c.Submit(ctx, client.Submit{
	ID:        id,
	Profile:   "standard@v1",
	Name:      "report.pdf",
	MediaType: "application/pdf",
	Content:   content,
})
if errors.Is(err, client.ErrContentTooLarge) {
	upload, uerr := c.Upload(ctx, "report.pdf", "application/pdf", file, client.UploadOptions{Attempts: 5})
	if uerr != nil {
		return uerr
	}
	job, err = c.CompleteUpload(ctx, client.CompleteUpload{Upload: upload, Profile: "standard@v1"})
}
```

Bunrei's root module builds against the client in this repository through `replace ./client`
in its `go.mod`, which never reaches a caller: a caller requires the published tag, never a
`replace`. The client's `go.mod` has no `replace` and does not require the root module.

The [service image](docs/image.md#publishing-it) releases by `image/v*` tag.

## Building out the service

The composition root, `internal/app`, is laid out as one file per layer of the architecture,
and those files are the build points:

- `infrastructure.go` for the services the application composes on
- `admin.go` for the administrative services
- `domain.go` for the domain services
- `reactors.go` for the process-lifetime entry points an occurrence drives
- `middleware.go` for the router-level middleware

The domain layer holds the job root, the `domain/jobs` package, which folds a job's events and
appends the next under the expected sequence, and the packages behind the API's routes. The
reactors layer holds the sweeper, whose object reclaimers are the `expiry` package. The nested
`client` module holds the protocol and its `Client`. Each package's documentation describes it.

[Building out the service](docs/building-out.md) covers how the layer files define and mount
their nodes, and walks through adding a domain service, an infrastructure service, an admin
service, a reactor, middleware, and configuration. It also lists the packages that may import a
provider.
