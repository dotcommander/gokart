# Reviewed SQLite schema baseline with Goose

From the repository root, run the example and tests with the module’s pinned SQLite and Goose dependencies.

```sh
cd docs/examples/schema-baseline
GOWORK=off go run .
GOWORK=off go test .
```

The command creates two temporary databases and prints the upgrade results.

```text
empty: upgraded to version 2; rerun unchanged
existing row: 42 Ada email=""
existing: upgraded to version 2; rerun unchanged
final schemas match
```

The embedded `00001_baseline.sql` is the reviewed starting schema. Version 2 adds an email column and index. The example models the prior release by applying version 1, inserting Ada and closing the database. The upgrade then reopens it.

Run the upgrade with a single schema writer. Before Goose changes the target, the example checks for an empty schema or an applied version history of `[0, 1]` or `[0, 1, 2]`. For an existing database, it replays the corresponding embedded migrations in a disposable reference database and compares the schema definitions, including Goose’s tracking table. This strict comparison rejects partial histories, unknown objects, and even equivalent hand-written DDL that differs from the reviewed SQL.
