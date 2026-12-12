# SQLite cursor pagination

From the repository root, run the example and tests with the module’s pinned GoKart SQLite dependency.

```sh
cd docs/examples/cursor-pagination
GOWORK=off go run .
GOWORK=off go test .
```

The demo creates a temporary SQLite database and prints `forward: [1 2] -> [3 4]; backward: [1 2]`.

The composite index and bound queries in `main.go` order posts by UTC Unix microseconds and a positive ID. The ID breaks timestamp ties. Each cursor encodes both values and the direction as base64 JSON. The query fetches one extra row to detect another page in the requested direction. For a backward read, the application reverses the returned rows so the display order stays consistent.

Each request reads current data. Inserts after the anchor can appear on later pages, and earlier inserts leave the anchor in place. Keep the ordering keys immutable and apply the same application filters on each page.
