# Examples

Complete application examples demonstrating GoKart patterns.

## Full Applications

| Example | Description |
|---------|-------------|
| [http-service/](http-service/) | Minimal HTTP API with chi router, response helpers, and graceful shutdown |
| [cli-app/](cli-app/) | Deterministic TV guide with injected arguments and writers |

Run these standalone modules with workspace replacements disabled:

```bash
cd examples/cli-app && GOWORK=off go run . now --channel WGBH
cd examples/http-service && GOWORK=off go run .
```

## Application recipes

Run these commands from the repository root. Each database demo creates a disposable SQLite database.

| Recipe | Command | Expected result and dependencies |
|---|---|---|
| [Mounted HTTP routes](http-service/main_test.go) | `(cd examples/http-service && GOWORK=off go test -run TestRoutes .)` | Health and greeting return 200, unknown route returns 404. Uses the module’s declared GoKart web release. |
| [Retrying an HTTP read](../web/retry_test.go) | `go test ./web -run '^ExampleRetryTransport$' -v` | The example passes after a connection error, a 503, and a successful third attempt. Uses GoKart web and an in-memory transport. |
| [Ordered concurrent work](../docs/examples/ordered-map/) | `go run ./docs/examples/ordered-map` | Prints `[9 1 16]` in input order with two workers. Uses the standard library. |
| [Cursor pagination](../docs/examples/cursor-pagination/) | `(cd docs/examples/cursor-pagination && GOWORK=off go run .)` | Pages through IDs 1–4 and returns to IDs 1–2. Uses GoKart SQLite. |
| [Scheduled command](../docs/examples/fslock/main.go) | `go run docs/examples/fslock/main.go` | Prints `running scheduled job`, or `skipped: job already running` with exit status 0 on contention. Requires Unix and GoKart fslock on a local filesystem. |
| [Embedded schema baseline](../docs/examples/schema-baseline/) | `(cd docs/examples/schema-baseline && GOWORK=off go run .)` | Fresh and existing databases reach version 2 with matching schemas. Ada’s existing row survives. Uses SQLite and Goose. |
| [Signed downloads and uploads](signed-storage/) | `(cd examples/signed-storage && GOWORK=off go run .)` | Prints signed GET and PUT request descriptions with 15-minute expiry. Uses the AWS SDK v2 and dummy credentials locally. |

For cron or launchd, build the [scheduled command](../docs/examples/fslock/main.go) with `go build -o scheduled-job docs/examples/fslock/main.go` and schedule the binary by absolute path. Invocations under the same user share a persistent lock file in the user configuration directory. Set `GOKART_JOB_DIR` to an absolute application-owned directory to select a different location. All cooperating jobs must use the same lock path on the same host and filesystem.

## Component Examples

For focused single-component examples, see [docs/examples/](../docs/examples/):

- [cache](../docs/examples/cache/) — Redis caching with Remember pattern **(needs Redis)**
- [cli](../docs/examples/cli/) — Cobra app for ecosystem-style CLIs
- [config](../docs/examples/config/) — Typed configuration with environment binding
- [fslock](../docs/examples/fslock/) — Nonblocking advisory file lock
- [full-service](../docs/examples/full-service/) — Combined PostgreSQL + cache + web service **(needs PostgreSQL + Redis)**
- [generator](../docs/examples/generator/) — Copy-paste `gokart new` / `add` / `--verify-only` flow
- [http-server](../docs/examples/http-server/) — HTTP router, bounded binding, and validation
- [kongapp](../docs/examples/kongapp/) — Caller-owned Kong tree with Initialize/cleanup
- [logger](../docs/examples/logger/) — Structured logging and file logger
- [migrate](../docs/examples/migrate/) — Goose migrations against a temp directory
- [postgres](../docs/examples/postgres/) — PostgreSQL connection and transactions **(needs PostgreSQL)**
- [sqlite](../docs/examples/sqlite/) — SQLite database operations
- [state](../docs/examples/state/) — Small CLI state under the platform config dir
- [upstream-direct](../docs/examples/upstream-direct/) — Same service with no GoKart imports (delete-the-wrapper path)
- [validate](../docs/examples/validate/) — Bounded binding and validation without opening a port
