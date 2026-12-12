# Rules for coding agents

These rules apply to any coding agent working in this repo. The human who runs
the agent is responsible for its output, as [CONTRIBUTING.md](./CONTRIBUTING.md#use-of-ai) says.

## Check your work

Run these before you say a change is done. All must pass.

```
go vet ./...
go test -race ./...
golangci-lint run
```

## Write code like the rest of the repo

- Write a failing test first, then the code that makes it pass.
- Add no code comments. Names say what. The why goes in the commit message, or
  in `docs/adr/` for a design decision.
- Keep `mcpclient/` stable. It is a public Go API.
- Respect the non-goals in [DESIGN.md](./DESIGN.md). mctop is a client, not a
  gateway, a scaffolder or a security scanner.
- Keep user-facing text short and plain. No em dashes.

## Pull requests

- One concern per pull request. Say what changed, why, and how you checked it.
- Do not add AI attribution lines to commits or pull requests.
