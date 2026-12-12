# mctop

[![release](https://img.shields.io/github/v/release/aloki-alok/mctop?label=release)](https://github.com/aloki-alok/mctop/releases)
[![ci](https://img.shields.io/github/actions/workflow/status/aloki-alok/mctop/ci.yml?branch=main&label=ci)](https://github.com/aloki-alok/mctop/actions/workflows/ci.yml)
[![license](https://img.shields.io/badge/license-MIT-blue)](./LICENSE)
[![go reference](https://pkg.go.dev/badge/github.com/aloki-alok/mctop.svg)](https://pkg.go.dev/github.com/aloki-alok/mctop/mcpclient)
[![openssf scorecard](https://api.scorecard.dev/projects/github.com/aloki-alok/mctop/badge)](https://scorecard.dev/viewer/?uri=github.com/aloki-alok/mctop)

A terminal client for MCP servers. Browse a server's tools, call them, and test
its contract in CI. Think `curl` and `k9s`, for the Model Context Protocol.

![mctop browsing a server, calling a tool, and showing the protocol trace](./docs/demo.gif)

## Highlights

- [Explore](https://mctop.org/docs/#explore) any server in a full-screen UI, with the raw protocol one key away.
- [Call](https://mctop.org/docs/#call) a tool from a script: `mctop call "uvx mcp-server-time" get_current_time timezone=UTC`.
- [Test](https://mctop.org/docs/#test) a server's contract in CI, so a renamed tool fails the build.
- [Lint](https://mctop.org/docs/#lint) the tool list for agents in seconds, with no API key.
- [Check clients](https://mctop.org/docs/#clients): which MCP clients the server works in, and why not.
- [Check sign-in](https://mctop.org/docs/#auth): whether clients, claude.ai included, can sign in over OAuth.
- [Measure agents](https://mctop.org/docs/#eval): how often a model finishes real tasks with your server.
- One static binary for macOS, Linux and Windows. MIT licensed.

## Install

```
curl -fsSL https://mctop.org/install | sh
brew install aloki-alok/tap/mctop
go install github.com/aloki-alok/mctop@latest
```

On Windows, download the zip from the [releases page](https://github.com/aloki-alok/mctop/releases).
`mctop upgrade` keeps any install current.
The installer and Homebrew set up tab completion for bash, zsh and fish. For another install, see `mctop help completion`.

## Quick start

```
mctop "uvx mcp-server-time"                       # open the interactive client
mctop ls https://mcp.deepwiki.com/mcp             # list a remote server's tools
mctop lint "uvx mcp-server-time"                  # score it for agents
```

A target is a command to spawn or an `http(s)://` URL. `mctop help` lists every command.

## Commands

```
  mctop <target>                open the interactive client against a server

explore
  mctop ls <target>             list tools, resources, and prompts
  mctop call <target> <tool>    call one tool and print the result

check
  mctop lint <target>           score the tool list for agents, no API key needed
  mctop clients <target>        which MCP clients the server works in, and why not
  mctop auth <url>              check that clients can sign in, claude.ai included

test in ci
  mctop test <spec.yaml>        run a contract, exit 0 on pass, 1 on fail
  mctop record <target>         browse a server and save the calls as a spec

agents
  mctop eval <tasks.yaml>       run real agents on tasks, report the pass rate
  mctop fix <tasks.yaml>        propose clearer tool descriptions, keep them only if agents pass more
  mctop tasks <session.jsonl>   turn a Claude Code session into eval tasks
  mctop guard <target>          proxy a server with a spend budget, dry runs and once-only writes
  mctop gen <openapi.yaml>      serve an OpenAPI spec as an MCP server
  mctop wait <target>           add a wait_for_event tool that wakes on a webhook or server change
  mctop mcp                     serve mctop's checks as MCP tools over stdio

sign in
  mctop login <url>             sign in to an OAuth server; other commands reuse the token
  mctop logout <url>            forget a server's cached token

mctop
  mctop upgrade                 update mctop to the latest release
  mctop version                 print the version
  mctop help [command]          show every command, or one command's flags and examples
  mctop completion <shell>      print a shell completion script for bash, zsh, or fish
```

## Documentation

- [mctop.org/docs](https://mctop.org/docs/): every command, with examples.
- [docs/guide.md](./docs/guide.md): the full reference, including the Go library and tracing.
- [DESIGN.md](./DESIGN.md) and [the decision records](./docs/adr/): what mctop is, is not, and why.

mctop does one job: drive and test one MCP server from a terminal. For a browser
UI, use the [MCP Inspector](https://github.com/modelcontextprotocol/inspector).
To generate a server from an API, use [mcpify](https://github.com/aloki-alok/mcpify).

## Contributing

Pull requests are welcome. Start with a
[good first issue](https://github.com/aloki-alok/mctop/labels/good%20first%20issue),
ask in [Discussions](https://github.com/aloki-alok/mctop/discussions), and read
[CONTRIBUTING.md](./CONTRIBUTING.md). Report security problems privately, as
[SECURITY.md](./SECURITY.md) explains.

## License

MIT. Built by [Alok Ranjan](https://alokranjan.me/).
