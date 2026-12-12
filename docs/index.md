# GoKart documentation

- **New CLI** — [Install GoKart and run a greeting](../README.md#start), then [choose a layout](../README.md#pick-your-shape).
- **Existing Go project** — [Choose a module](../README.md#packages) and install it with `go get`. You can skip the generator.
- **Existing scaffold** — [Add integrations](components/generator.md) or [resolve file conflicts](generated-code.md).
- **Upgrading** — Read the [release notes](../CHANGELOG.md) and [migration guide](../MIGRATION.md).

## Newcomer path

1. [Why GoKart?](why-gokart.md) — decide whether to use GoKart, copy its generated patterns, or use upstream packages directly.
2. [Build a TV guide CLI](getting-started.md) — rename a generated command, render a table, filter it, test it, and build the binary.
3. [Own the generated code](generated-code.md) — understand rewrite boundaries, manifests, conflicts, removal, and escape hatches.
4. [Recipes](recipes.md) — copy focused application patterns.
5. [Testing](testing.md) — test commands, actions, SQLite, HTTP, and service integrations.
6. [Build a SQLite CLI](sqlite-cli.md) — add persistent state after the flat command boundary is familiar.
7. [Full-service example](examples/README.md#service-composition) — expand the same model to PostgreSQL, Redis, and HTTP.

The canonical maintainer boundary is [GoKart philosophy](../PHILOSOPHY.md). These guides translate it into application-development choices.

## Reference

- [Generator](components/generator.md), [CLI](api/cli.md), [Kong lifecycle](components/kongapp.md), and [configuration and state](api/gokart.md)
- [Logger](components/logger.md)
- [File locks](components/fslock.md)
- [SQLite](components/sqlite.md), [PostgreSQL](components/postgres.md), and [migrations](components/migrate.md)
- [Redis cache](components/cache.md)
- [Web](components/web.md), [responses](components/response.md), and [validation](components/validate.md)
- [Runnable examples](examples/README.md)
