# Contributing to mctop

Thanks for helping out. mctop is a single Go binary; the loop is small.

## Build and test

```
ks ci
```

`ks ci` runs `go vet`, `go test -race` and the [kagestack](https://github.com/aloki-alok/kagestack) checks, the same gate CI runs. Without `ks`, run `go vet ./...` and `go test -race ./...`.

`go run . <target>` runs your working copy against a server. The `examples/`
directory has a demo server to point it at:

```
go run ./examples/demoserver        # serves :8080
go run . http://localhost:8080/mcp
```

## Layout

- `mcpclient` is the public Go client: connect, list, call. It wraps the official Go SDK.
- `internal/tui` is the interactive client.
- `internal/cli` holds the headless subcommands (`ls`, `call`, `test`, ...).
- `internal/spec` parses and runs CI contracts.
- `DESIGN.md` is the why: the problem, the non-goals, and the shape. Read it
  before a large change so a feature lands where it belongs.
- `docs/adr/` records each design decision with its reason. Code carries no
  comments: names say what, and the why goes in an ADR or the commit message.
- `scripts/demo-gif.sh` re-renders `docs/demo.gif` with [vhs](https://github.com/charmbracelet/vhs).

## Pull requests

- Keep each PR to one concern, with a clear title that says the intent.
- Add a test for behavior you change, especially in `mcpclient` and
  `internal/spec` where a wrong result would lie to someone's CI.
- `ks ci` must pass. CI runs it on every PR, plus tests on macOS and golangci-lint.
- Match the surrounding style. No new dependency without a reason in the PR.

## Reporting bugs

Open an issue with the version (`mctop version`), the target, and the protocol
trace (press `T` in the TUI) when a call behaves unexpectedly. Redact any tokens.
