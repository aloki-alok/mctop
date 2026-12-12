# Contributing to mctop

Thanks for helping. mctop is one Go binary, and the loop from clone to pull
request is short.

## Find something to work on

- Issues labeled [good first issue](https://github.com/aloki-alok/mctop/labels/good%20first%20issue)
  are small and well scoped. Issues labeled
  [help wanted](https://github.com/aloki-alok/mctop/labels/help%20wanted) are
  ready for anyone. You do not need permission to start on either. Leave a
  comment so two people do not build the same thing.
- A bug report with a protocol trace is a good start too.
- For a new feature, open a [discussion](https://github.com/aloki-alok/mctop/discussions)
  or an issue before you write code. Each feature is maintained for years, so
  the design gets agreed first. A feature pull request without that talk will
  probably be closed. Read the non-goals in [DESIGN.md](./DESIGN.md) first.

## Build and test

You need Go (the version in `go.mod`). Nothing else.

```
git clone https://github.com/aloki-alok/mctop && cd mctop
go build .
go vet ./... && go test -race ./...
```

`go run . <target>` runs your working copy against a server. The `examples/`
directory has a demo server to point it at:

```
go run ./examples/demoserver        # serves :8080
go run . http://localhost:8080/mcp
```

CI also runs [golangci-lint](https://golangci-lint.run/) with `.golangci.yml`,
tests on macOS, and the [kagestack](https://github.com/aloki-alok/kagestack)
checks. If you have `ks` installed, `ks ci` runs the same gate locally.

## Find your way around

| Path | What it holds |
| --- | --- |
| `mcpclient/` | The public Go client: connect, list, call. It wraps the official Go SDK. |
| `internal/tui/` | The interactive client. |
| `internal/cli/` | The headless commands (`ls`, `call`, `test`, `lint`, `auth`, ...). |
| `internal/spec/` | Parses and runs CI contracts. |
| `internal/oauth/` | Sign-in, and the `mctop auth` readiness checks. |
| `examples/` | Runnable specs and a demo server. |
| `DESIGN.md` | The problem, the non-goals and the shape. |
| `docs/adr/` | One record per design decision, with its reason. |

## Write the change

- Write the test first. Add a test for each behavior you change, mainly in
  `mcpclient`, `internal/spec` and `internal/oauth`, where a wrong result lies
  to someone's CI or sign-in.
- Code carries no comments. Names say what the code does. The why goes in the
  commit message, or in a new record under `docs/adr/` for a design decision.
- Match the surrounding style. Add a dependency only with a reason in the pull
  request.
- If the change is visible to users, say so in the pull request in one line a
  user would understand. That line goes into [CHANGELOG.md](./CHANGELOG.md) at
  release time.
- If you change the TUI, re-render `docs/demo.gif` with
  `scripts/demo-gif.sh` ([vhs](https://github.com/charmbracelet/vhs)).

## Open the pull request

- One concern per pull request, with a title that says the outcome.
- Say what changed, why, and how you checked it. Link the issue with
  `Closes #N`.
- CI must be green. A maintainer reviews, then squash-merges.

## Use of AI

AI tools are welcome, and mctop itself is built with them. You stay
responsible for what you submit:

- Understand every line, and be able to explain the change in your own words.
- Run the tests yourself. Do not submit code you have not run.
- Write issue and review replies yourself. Do not paste a model's answer.

Coding agents read [AGENTS.md](./AGENTS.md) for the repo rules.

## Report a bug

Open an [issue](https://github.com/aloki-alok/mctop/issues/new/choose) with
the version (`mctop version`), the target, and the protocol trace (press `T` in
the TUI) when a call behaves unexpectedly. Redact any token. Report a security
problem privately, as [SECURITY.md](./SECURITY.md) explains.

## Releases

A maintainer tags `vX.Y.Z` on `main`. The release workflow builds, signs and
publishes the binaries, and updates the Homebrew tap.

## License

By contributing, you agree that your contribution is licensed under the
[MIT license](./LICENSE), like the rest of mctop.
