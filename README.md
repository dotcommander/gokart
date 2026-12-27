# GoKart

> **Archived:** This repository is archived and no longer maintained.

## Alternatives

- **[Melkeydev/go-blueprint](https://github.com/Melkeydev/go-blueprint)** — Closest direct replacement for GoKart's scaffolding side. An interactive Go CLI (also on Homebrew via `brew install go-blueprint`) that generates plain, user-owned Go projects with your choice of framework (Chi, Gin, Fiber), database driver, and extras like HTMX/Templ, Tailwind v4, Docker, GitHub Actions, and WebSockets.
- **[mikestefanello/pagoda](https://github.com/mikestefanello/pagoda)** — Best batteries-included full-stack starter in Go, bundling Echo, Ent ORM, Gomponents, HTMX, auth/sessions, an admin panel, cache, queues, cron, auto-migrations, and a DI service container.
- **[go-kratos/kratos-layout](https://github.com/go-kratos/kratos-layout)** — Best for production microservices, giving you HTTP + gRPC, protobuf/OpenAPI codegen, Wire DI, and layered service/biz/data packages. If you want a Laravel-style Go framework with ORM, queues, and auth, **[Goravel](https://github.com/goravel/goravel)** is another popular option.

---

Generate a Go CLI or use the [individual packages](#packages) in an existing application.
Generated projects use Kong and import their dependencies directly. You can build,
test, and edit them without GoKart.

[Documentation](docs/index.md) · [Generator flags](docs/components/generator.md) · [Examples](docs/examples/README.md) · [Design choices](docs/why-gokart.md) · [Releases](https://github.com/dotcommander/gokart/releases)

## Start

Use Go 1.26 or newer. Run these commands in a directory where you want to create
a new folder named `hello`. The first run downloads dependencies.

```bash
go install github.com/dotcommander/gokart/cmd/gokart@v0.20.1
gokart new hello --example
cd hello
go run . greet --name World
```

Expected output from the last command is `Hello, World`.

If your shell cannot find `gokart`, add the directory printed by `go env GOBIN`
to your PATH. If that prints nothing, use the `bin` directory under `go env GOPATH`.
Run `gokart config show` to check which binary and version you are using.

## Pick your shape

Choose the layout before creating a project. Run each example from the parent directory.

| Layout | Create | Run from the project directory | Add integrations later |
|---|---|---|---|
| Single package | `gokart new hello --example` | `go run . greet --name World` | Edit the Go code directly |
| Multiple packages | `gokart new mycli --structured --example` | `go run ./cmd greet --name World` | `gokart add` |
| Multiple packages with SQLite | `gokart new counter --db sqlite --example` | `go run ./cmd greet --name World` | `gokart add` |

Omit `--example` for an empty command tree. Use `--global` for user-level
configuration. It preserves the chosen layout. Integration flags such as
`--db postgres`, `--redis`, and `--ai` select the structured layout.

## Add things later

From the parent directory, try a change in the structured `mycli` project above.

```bash
cd mycli
gokart add sqlite --dry-run
gokart add sqlite
go test ./...
```

Keep `.gokart-manifest.json` in version control. GoKart uses it to detect
edits before updating generated files. See [file ownership and conflicts](docs/generated-code.md).
Flat projects have no manifest and `gokart add` exits with code 10.

## Next

- [Turn the greeting into a TV guide](docs/getting-started.md)
- [Save data with SQLite](docs/sqlite-cli.md)
- [Try complete applications](examples/) or [individual recipes](docs/recipes.md)
- [Contribute a change](CONTRIBUTING.md)

## Packages

Each package has its own Go module. From an existing module, install only the
one you need. For example, to use the file logger, run
`go get github.com/dotcommander/gokart/logger@v0.20.1`.

| Module | Purpose |
|---|---|
| [`gokart`](https://pkg.go.dev/github.com/dotcommander/gokart) | Typed configuration, platform config directories, and JSON state persistence. |
| [`gokart/kongapp`](https://pkg.go.dev/github.com/dotcommander/gokart/kongapp) | Caller-owned Kong command trees with context, streams, and teardown. See [Kong lifecycle](docs/components/kongapp.md). |
| [`gokart/web`](https://pkg.go.dev/github.com/dotcommander/gokart/web) | chi router/server construction, JSON responses, bounded binding, and validation. |
| [`gokart/postgres`](https://pkg.go.dev/github.com/dotcommander/gokart/postgres) | pgx pool setup and transaction helpers. Generated scaffolds use pgxpool directly. |
| [`gokart/sqlite`](https://pkg.go.dev/github.com/dotcommander/gokart/sqlite) | Zero-CGO SQLite setup and operations. Generated scaffolds use modernc.org/sqlite directly. |
| [`gokart/migrate`](https://pkg.go.dev/github.com/dotcommander/gokart/migrate) | goose migrations. |
| [`gokart/cache`](https://pkg.go.dev/github.com/dotcommander/gokart/cache) | Redis construction, prefixes, JSON operations, and `Remember`. Generated scaffolds use go-redis directly. |
| [`gokart/logger`](https://pkg.go.dev/github.com/dotcommander/gokart/logger) | `log/slog` setup. |
| [`gokart/cli`](https://pkg.go.dev/github.com/dotcommander/gokart/cli) | Legacy Cobra helpers for established apps. New apps: generated Kong code. |
| [`gokart/fslock`](https://pkg.go.dev/github.com/dotcommander/gokart/fslock) | Advisory whole-file locks for cross-process coordination. See [file locks](docs/components/fslock.md). |

## More

GoKart is v0.x (pre-1.0). Breaking changes are recorded in [CHANGELOG.md](CHANGELOG.md). Scaffolds from before v0.14 can be converted with `gokart detach`. Upgrading from an older API? See [MIGRATION.md](MIGRATION.md). Design boundary: [PHILOSOPHY.md](PHILOSOPHY.md).

License: [MIT](LICENSE)
