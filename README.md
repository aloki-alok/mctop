# mctop: lint, test and eval MCP servers

[![release](https://img.shields.io/github/v/release/aloki-alok/mctop?label=release)](https://github.com/aloki-alok/mctop/releases)
[![ci](https://img.shields.io/github/actions/workflow/status/aloki-alok/mctop/ci.yml?branch=main&label=ci)](https://github.com/aloki-alok/mctop/actions/workflows/ci.yml)
[![license](https://img.shields.io/badge/license-MIT-blue)](./LICENSE)
[![go reference](https://pkg.go.dev/badge/github.com/aloki-alok/mctop.svg)](https://pkg.go.dev/github.com/aloki-alok/mctop/mcpclient)
[![openssf scorecard](https://api.scorecard.dev/projects/github.com/aloki-alok/mctop/badge)](https://scorecard.dev/viewer/?uri=github.com/aloki-alok/mctop)

mctop runs your own Claude Code against your MCP server, and names the step that breaks and the fix.
It needs no API key and no model call. It also checks sign-in, costs and tool text, and fails your build when a tool breaks.

**[Score your server in the browser](https://mctop.org/score/)** · [Docs](https://mctop.org/docs/) · [Leaderboard](https://mctop.org/leaderboard/)

![mctop browsing an MCP server, calling a tool, and showing the protocol trace](./docs/demo.gif)

## See if your server works in Claude Code

```
$ mctop try https://your-server.example/mcp
does not work in Claude Code · https://your-server.example/mcp · Claude Code 2.1.358

  pass  start     the server answers and lists 10 tools
  fail  connect   Claude Code asks for a sign-in, yet mctop lists the tools without one: the server answered server/discover with 401
                  fix: answer a method the server does not know with JSON-RPC error -32601, and keep 401 for requests that need a sign-in
  pass  fix       tried it: with only this change, Claude Code connects and shows 10 of 10 tools
```

That is a real public server, with its address removed. mctop put the fix in front of the server and ran Claude Code again to prove it.

## See what an agent sees

```
$ mctop lint https://huggingface.co/mcp
co.huggingface/mcp 0.5.9 · MCP 2026-07-28
score 94/100 · 3 tools · about 1657 tokens per agent turn

hf_fs
  medium  heavy-tool             this tool costs about 1115 tokens on every agent turn
                                 fix: cut words from the description and the parameters: text costs the same in either place
```

An agent that loads your tools reads the whole list again on every turn, a bit like reading the full menu before each bite.
We [measured 1,463 public servers](https://alokranjan.me/blog/mcp-server-cost/) picked at random, one per site, on 25 December 2026. The middle one adds about 1,300 tokens to every turn, 7% add more than 10,000, and 45% have a parameter with no description.

## Install

```
curl -fsSL https://mctop.org/install | sh
brew install aloki-alok/tap/mctop
go install github.com/aloki-alok/mctop@latest
```

Pick one. mctop is a single program for macOS, Linux and Windows. On Windows, download the zip from the [releases page](https://github.com/aloki-alok/mctop/releases).
`mctop upgrade` keeps any install current. The installer and Homebrew also set up tab completion for bash, zsh and fish.

## Try it

```
mctop try https://mcp.deepwiki.com/mcp            # see if it works in your Claude Code
mctop https://mcp.deepwiki.com/mcp                # browse the tools and call them
mctop lint "uvx mcp-server-time"                  # score a server for agents
mctop clients https://mcp.deepwiki.com/mcp        # check it against each client's limits
```

A target is a command that starts a server, or an `https://` address.

## Test an MCP server in GitHub Actions

This scores your server on every pull request, and fails the build below 85:

```yaml
permissions:
  contents: read
  pull-requests: write
steps:
  - uses: actions/checkout@v7
  - uses: aloki-alok/mctop@v0.25.0
    with:
      target: node dist/server.js
      min-score: 85
      comment: true
```

To pin what each tool must return, so a renamed tool fails the build, write a [contract](https://mctop.org/docs/#test) and run `mctop test`.

## Add the score to your README

[![mctop score for Context7](https://mctop.org/badge.svg?url=https%3A%2F%2Fmcp.context7.com%2Fmcp)](https://mctop.org/leaderboard/)

The badge follows the newest scan of public servers. Put your server's address in place of this one, URL-encoded:

```markdown
[![mctop score](https://mctop.org/badge.svg?url=https%3A%2F%2Fmcp.context7.com%2Fmcp)](https://mctop.org/leaderboard/)
```

## What it does

| You want to | Run |
|---|---|
| Find out why an agent picks the wrong tool | [`mctop lint`](https://mctop.org/docs/#lint) |
| Measure how often a model finishes real tasks | [`mctop eval`](https://mctop.org/docs/#eval) |
| Get clearer tool descriptions, kept only if agents pass more | [`mctop fix`](https://mctop.org/docs/#fix) |
| Catch a broken tool in CI | [`mctop test`](https://mctop.org/docs/#test) |
| Check that Claude and other clients can sign in with OAuth | [`mctop auth`](https://mctop.org/docs/#auth) |
| See if the server works in the real Claude Code | [`mctop try`](https://mctop.org/docs/#try) |
| See which clients would cut your server short | [`mctop clients`](https://mctop.org/docs/#clients) |
| Call a tool from a script | [`mctop call`](https://mctop.org/docs/#call) |
| Let your coding agent run these checks | [`mctop mcp`](https://mctop.org/docs/#agents) |

## Every command

```
  mctop <target>                open the interactive client against a server

explore
  mctop ls <target>             list tools, resources, and prompts
  mctop call <target> <tool>    call one tool and print the result

check
  mctop lint <target>           score the tool list for agents, no API key needed
  mctop try <target>            run your own Claude Code against the server and name the step that breaks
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

## mctop or the MCP Inspector?

Use the [MCP Inspector](https://github.com/modelcontextprotocol/inspector) when you want the official tool for looking at a server in a browser.
Use mctop when you want a score, a list of fixes, or a check that runs in CI. Lots of people will want both.
To make a server from an API you already have, run `mctop gen` on its OpenAPI spec.

## Contributing

Pull requests are welcome. Start with a
[good first issue](https://github.com/aloki-alok/mctop/labels/good%20first%20issue),
ask in [Discussions](https://github.com/aloki-alok/mctop/discussions), and read
[CONTRIBUTING.md](./CONTRIBUTING.md). Report security problems privately, as
[SECURITY.md](./SECURITY.md) explains.

## License

MIT. Built by [Alok Ranjan](https://alokranjan.me/).
