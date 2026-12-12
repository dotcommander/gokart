# Build a TV guide CLI

Use Go 1.26 or newer. Follow the [PATH instructions](../README.md#start) if your shell cannot find `gokart`.

```bash
go install github.com/dotcommander/gokart/cmd/gokart@v0.20.1
gokart new tvguide --example
cd tvguide
```

You now have a small, verified CLI in one package. This tutorial turns the
generated `greet` example into an offline TV guide using only deterministic
fixture data and the Go standard library.

## 1. Start with the generated example

The flat scaffold keeps everything in `main.go`. Its `run` function accepts an
argument slice and output writers, so command tests do not need to replace
`os.Args`, `os.Stdout`, or `os.Stderr`.

Run the generated test and command before changing them:

```bash
go test ./...
go run . greet --name World
```

## 2. Replace the greeting with a schedule

In `main.go`, add `"strings"` and `"text/tabwriter"` to the import block.
Keep the existing `io` import. Replace everything from `type CLI struct`
up to, but excluding, `func run(` with this block. This replaces both
`GreetCommand` and its method. Leave `run` and `main` unchanged.

```go
type CLI struct {
	Version kong.VersionFlag `name:"version" help:"Print version information and quit."`
	Now     NowCommand       `cmd:"" help:"Show programs airing now."`
}

type Program struct {
	Channel string
	Starts  string
	Title   string
}

var schedule = []Program{
	{Channel: "WGBH", Starts: "8:00 PM", Title: "Nature: Wild Coast"},
	{Channel: "WGBX", Starts: "8:00 PM", Title: "The Great British Bake Off"},
	{Channel: "WCVB", Starts: "8:30 PM", Title: "Chronicle"},
}

type NowCommand struct {
	Channel string `short:"c" help:"Only show this channel."`
}

func (c *NowCommand) Run(kctx *kong.Context) error {
	programs := schedule
	if c.Channel != "" {
		programs = programsForChannel(schedule, c.Channel)
		if len(programs) == 0 {
			return fmt.Errorf("no programs found for channel %q", c.Channel)
		}
	}
	return writePrograms(kctx.Stdout, programs)
}

func programsForChannel(programs []Program, channel string) []Program {
	selected := make([]Program, 0, len(programs))
	for _, program := range programs {
		if strings.EqualFold(program.Channel, channel) {
			selected = append(selected, program)
		}
	}
	return selected
}

func writePrograms(w io.Writer, programs []Program) error {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	if _, err := fmt.Fprintln(tw, "CHANNEL\tSTARTS\tPROGRAM"); err != nil {
		return err
	}
	for _, program := range programs {
		if _, err := fmt.Fprintf(tw, "%s\t%s\t%s\n", program.Channel, program.Starts, program.Title); err != nil {
			return err
		}
	}
	return tw.Flush()
}
```

Kong maps the `Now` field to the `now` command. Without a filter it prints
all three listings. With `--channel` it matches channels regardless of case.
Returning the error from `Flush` lets the caller detect a failed write.

```bash
go run . now
go run . now --channel WGBH
```

The second command prints

```text
CHANNEL  STARTS   PROGRAM
WGBH     8:00 PM  Nature: Wild Coast
```

## 3. Update the command tests

Replace the **entire** contents of `main_test.go`. The generated greeting
and writer tests both invoke the old command.

```go
package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestRunFiltersByChannel(t *testing.T) {
	var stdout, stderr bytes.Buffer
	err := run(t.Context(), []string{"now", "--channel", "WGBH"}, &stdout, &stderr)
	if err != nil {
		t.Fatal(err)
	}
	if got := stdout.String(); !strings.Contains(got, "Nature: Wild Coast") || strings.Contains(got, "Chronicle") {
		t.Fatalf("unexpected output:\n%s", got)
	}
}

type brokenWriter struct{ err error }

func (w brokenWriter) Write([]byte) (int, error) { return 0, w.err }

func TestNowReportsWriteFailure(t *testing.T) {
	want := errors.New("write failed")
	err := run(t.Context(), []string{"now"}, brokenWriter{want}, &bytes.Buffer{})
	if !errors.Is(err, want) {
		t.Fatalf("got %v, want %v", err, want)
	}
}
```

For more cases, see the [complete application](../examples/cli-app/main.go)
and its [tests](../examples/cli-app/main_test.go).

## 4. Test and build

From the `tvguide` directory, run

```bash
go test ./...
go build -o tvguide .
./tvguide now
./tvguide now --channel WGBH
```

Flat projects build from `.`. Structured projects use `./cmd`, but this tutorial
stays with the default single-package layout.

## 5. Choose the next input boundary

Keep `Program` and `writePrograms` unchanged while replacing only the fixture
loader.

For a local export, decode a JSON array from a bounded reader:

```go
decoder := json.NewDecoder(io.LimitReader(file, 1<<20))
if err := decoder.Decode(&programs); err != nil {
	return fmt.Errorf("decode schedule: %w", err)
}
```

For an HTTP source, make cancellation part of the request boundary:

```go
req, err := http.NewRequestWithContext(ctx, http.MethodGet, sourceURL, nil)
if err != nil {
	return fmt.Errorf("create schedule request: %w", err)
}
resp, err := client.Do(req)
```

Provider selection, credentials, licensing, caching, and live listings are
intentionally outside this beginner path. When the CLI needs managed
integrations, start that project with `--structured`. See the
[generator reference](components/generator.md) and the separate
[SQLite CLI tutorial](sqlite-cli.md).
