# Contributing to GoKart

Thank you for helping improve GoKart. Keep changes focused, preserve the public package boundaries, and include tests for behavior changes.

## Development setup

Use Git, Bash, and Go 1.26.3 (the toolchain selected by [go.work](go.work)).
Install [golangci-lint v2](https://golangci-lint.run/docs/welcome/install/local/) for linting.
The race detector also needs CGO and a C compiler on supported platforms.

```bash
git clone https://github.com/dotcommander/gokart.git
cd gokart
go env GOWORK
go run ./cmd/gokart --help
```

`go env GOWORK` should print the checkout’s `go.work` path. The first run
downloads dependencies. You can use the CLI from source without installing it.

## Check a change

Run commands from the repository root. GoKart has several modules, so
`go test ./...` at the root skips nested modules. Pick the affected package first.

```bash
go test ./docs                         # documentation links and install commands
go test ./logger/...                   # example of a library module
go test ./cmd/gokart/internal/generator -run Golden
```

For the complete workspace and standalone module checks, run the scripts directly.
No Git hooks or task runner are required.

```bash
scripts/verify-workspace.sh all
scripts/lint.sh
```

When preparing a release, update the GoKart install and dependency commands in
the README and guides to match the newest release heading in [CHANGELOG.md](CHANGELOG.md).

Generator changes must update the embedded templates, their golden trees, CLI help contracts, and documentation together. Regenerate and recheck goldens with:

```bash
GOKART_UPDATE_GOLDEN=1 go test ./cmd/gokart/internal/generator -run Golden
go test ./cmd/gokart/internal/generator -run Golden
```

Before opening a pull request, run the command-module race suite and ensure `git diff --check` is clean:

```bash
(cd cmd/gokart && go test -race ./...)
git diff --check
```

Do not commit generated binaries, credentials, local configuration, or unrelated cleanup.

## Pull requests

- Explain the user-visible behavior and compatibility impact.
- Call out generated-code or module-version changes explicitly.
- Include the exact verification commands you ran.
- Keep commits reviewable and use conventional commit subjects.

Security reports do not belong in public issues. Follow [SECURITY.md](SECURITY.md).
