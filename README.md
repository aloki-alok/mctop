# mctop

[![release](https://img.shields.io/github/v/release/aloki-alok/mctop?label=release)](https://github.com/aloki-alok/mctop/releases)
[![ci](https://img.shields.io/github/actions/workflow/status/aloki-alok/mctop/ci.yml?branch=main&label=ci)](https://github.com/aloki-alok/mctop/actions/workflows/ci.yml)
[![license](https://img.shields.io/badge/license-MIT-blue)](./LICENSE)
[![go reference](https://pkg.go.dev/badge/github.com/aloki-alok/mctop.svg)](https://pkg.go.dev/github.com/aloki-alok/mctop/mcpclient)
[![openssf scorecard](https://api.scorecard.dev/projects/github.com/aloki-alok/mctop/badge)](https://scorecard.dev/viewer/?uri=github.com/aloki-alok/mctop)

A terminal client for MCP servers. Connect to any server, browse its tools,
resources, and prompts, call them, and watch the result, without leaving the
shell. Then assert the server's contract in CI so a renamed tool or a drifted
schema fails the build instead of breaking an agent in production.

Think `curl` and `k9s`, but for the Model Context Protocol. Open source under
MIT, one static binary for macOS, Linux and Windows, and contributions are
welcome: start at [Contributing](#contributing).

Looking for the memcached monitor? That is a different mctop. This one speaks MCP.

![mctop browsing a server, calling a tool, and showing the protocol trace](./docs/demo.gif)

## What it does

- **Explore** a server interactively: browse tools, resources, and prompts, fill
  a tool's arguments in a schema-driven form, and read the result.
- **Script** it headless: `mctop ls` to list, `mctop call` for one-shot calls.
- **Test** it in CI: `mctop test spec.yaml` runs a contract and exits non-zero
  when it breaks.
- **Lint** it for agents: `mctop lint <target>` scores the tool list in seconds,
  with no API key.
- **Check clients**: `mctop clients <target>` shows which MCP clients the server
  works in, and the limit it breaks in the others.
- **Check sign-in**: `mctop auth <url>` shows whether clients can register and
  sign in to an OAuth server, claude.ai included, and what to fix.

## When to use something else

mctop does one job: drive and test one MCP server from a terminal. Reach for
another tool when you need:

- A browser UI, or rendered MCP Apps: the official
  [MCP Inspector](https://github.com/modelcontextprotocol/inspector).
- One endpoint in front of many servers: an MCP gateway. mctop talks to one
  server at a time.
- A new MCP server generated from an API:
  [mcpify](https://github.com/aloki-alok/mcpify).
- A scan of tool descriptions for prompt injection: a security scanner.

The reasons are in [DESIGN.md](./DESIGN.md#2-non-goals-v1).

## Install

```
curl -fsSL https://mctop.org/install | sh
```

Or with Homebrew, or the Go toolchain:

```
brew install aloki-alok/tap/mctop
go install github.com/aloki-alok/mctop@latest
```

Then `mctop upgrade` keeps it current, however you installed it. On Windows,
download the zip from the [releases page](https://github.com/aloki-alok/mctop/releases).
Every release is signed. [SECURITY.md](./SECURITY.md#verify-a-release) shows how to verify one.

## Usage

```
mctop <target>                 open the interactive client against a server
mctop ls <target>              list tools, resources, and prompts
mctop lint <target>            score the tool list for agents, no API key needed
mctop clients <target>         which MCP clients the server works in, and why not
mctop tasks <session.jsonl>    turn a Claude Code session into eval tasks
mctop mcp                      serve mctop's checks as MCP tools, for agents
mctop call <target> <tool>     call one tool and print the result
mctop auth <url>               check what a client needs to sign in, claude.ai included
mctop login <url>              log in to an OAuth-protected server
mctop test <spec.yaml>         run a contract, exit 0 on pass, 1 on fail
mctop record <target>          browse a server and save the calls as a spec
mctop upgrade                  update to the latest release
```

A target is either a command to spawn (`"uvx mcp-server-time"`) or an
`http(s)://` URL. For an older server that needs the legacy SSE transport, add
`--sse`.

```
mctop call "uvx mcp-server-time" get_current_time timezone=UTC
```

Arguments are `key=value` pairs (values that look like JSON, such as numbers,
booleans, arrays, and objects, are typed; anything else is a string), or a
single `--json '{...}'` object.

## Interactive mode

Run `mctop <target>` with no subcommand to open the full-screen client: browse
tools, resources, and prompts; press enter on a tool to fill its arguments in a
schema-driven form and run it; read the result, then go again.

```
↑↓ move    enter open    / search    tab switch section    T trace    ? keys    q quit
```

Results render as readable fields and tables instead of raw JSON. When the
result is a list of records, `↑`/`↓` select a row and `enter` expands it into a
full, untruncated view; `esc` collapses back to the list. Press `t` for the raw
JSON, `y` to copy, `r` to re-run, `e` to edit the arguments, and `esc` (or `←`)
to go back.

Press `T` to see the raw protocol: every JSON-RPC frame that crossed the wire,
each tagged with its direction, method, and time, above its JSON. It reads like
the web Inspector's network pane, without leaving the terminal, so you can see
exactly what a server sent back when a call surprises you.

Vim motions (`h`/`j`/`k`/`l`, `g`/`G`) are on by default; `V` toggles them and the
choice is remembered. The arrow keys always work either way. Press `?` for the
full list of keys.

## Authentication

For OAuth-protected servers, log in once and mctop handles the token after that:

```
mctop login  https://api.example.com/mcp   # opens the browser, caches the token
mctop ls     https://api.example.com/mcp   # uses it automatically
mctop logout https://api.example.com/mcp   # forgets it
```

The token is cached per host and refreshed as needed, so you log in once per
server, not per command. For servers that take a static token instead, pass it
with `-H` (repeatable):

```
mctop ls https://api.example.com/mcp -H "Authorization: Bearer $TOKEN"
```

## Testing in CI

A spec describes what a server must expose and how its calls must behave. `mctop
test` exits non-zero when the contract breaks, so it gates a build.

```yaml
server:
  url: "https://api.example.com/mcp"
  # sse: true                          # for a legacy HTTP+SSE server
  headers:
    Authorization: "Bearer ${TOKEN}"   # expanded from the environment
expect:
  tools: [search, fetch]
  schemas:                             # pinned input schemas
    search:
      type: object
      properties:
        query: { type: string }
      required: [query]
calls:
  - tool: search
    args: { query: "hello" }
    assert:
      not_error: true
      contains: "results"
      max_tokens: 20000                # the default budget is 10,000
```

```
mctop test spec.yaml --report json
```

A pinned schema fails the run when any part of it changes, and the report names
the field: `properties.query.type: was "string", now "integer"`.

Every call also fails when its reply cuts text in place (such as
`...[truncated 2044 chars]`), because an agent that writes that text back loses
data. A reply over 10,000 tokens fails too, since that is where Claude Code
starts to warn. Set `max_tokens` on a call to change its budget.

Every run also checks how the server behaves, with no spec lines needed:

| Check | Fails when |
|---|---|
| `bad_arguments` | a tool called with a required argument missing answers with a protocol error, or succeeds, instead of returning a result with `isError`. Only tools marked read-only are called, and only when a required argument has no default. |
| `resource_links` | a `resource_link` in a call's reply does not open with `resources/read`. |
| `stable_list` | a second connection lists different tools, or the same tools in another order. |
| `origin` | a local Streamable HTTP server accepts a request from a foreign `Origin` instead of returning 403. Public URLs, HTTP+SSE servers and servers that ask for a login first are skipped. |

Turn a check off in the spec:

```yaml
checks:
  origin: false
```

You don't have to write a spec by hand: `mctop record <target> -o spec.yaml`
opens the interactive client and saves every tool call you make as a spec step,
asserting the error status it observed and pinning the schema of each tool you
called. Headers passed with `-H` are written as
`$NAME` environment references, so the file is safe to commit. Sharpen the
recorded steps with `contains` assertions where it strengthens the contract.

### In GitHub Actions

Point `MCTOP_INSTALL_DIR` at a directory you can write, add it to `PATH`, and
run the spec:

```yaml
    - run: curl -fsSL https://mctop.org/install | MCTOP_INSTALL_DIR="$HOME/.local/bin" sh
    - run: echo "$HOME/.local/bin" >> "$GITHUB_PATH"
    - run: mctop test spec.yaml --report json
```

## Linting a server for agents

`mctop lint` reads the tool list and scores it out of 100. Each finding names its tool and a fix. It needs no agent and no API key.

```
$ mctop lint "docker run -i --rm -e GITHUB_PERSONAL_ACCESS_TOKEN ghcr.io/github/github-mcp-server"
github-mcp-server v2.2.0 · MCP 2025-11-25
score 86/100 · 46 tools · about 31309 tokens per agent turn

server
  medium  heavy-tool-list        the tool list costs about 31309 tokens on every agent turn
                                 fix: split tools into toolsets an agent enables on demand, and trim long descriptions
```

It checks for:

- empty or short descriptions,
- undocumented parameters,
- a missing `outputSchema` or missing annotations,
- tools that cost over 1,000 tokens,
- "get" and "read" tools with no argument to choose how much comes back (a view, a field list, a range or a page),
- duplicate names, and duplicate or overlapping descriptions,
- a tool list over 10,000 tokens,
- an old protocol version,
- tool names outside the spec's format (1 to 128 letters, digits, `_`, `-` or `.`),
- input and output schemas that are not valid JSON Schema 2020-12, or have a `$ref` that does not resolve,
- the deprecated logging capability and the deprecated HTTP+SSE transport,
- an `anthropic/maxResultSizeChars` over 500,000, which Claude Code ignores,
- injection phrases, data-exfiltration instructions and hidden Unicode in a tool's text, its title or its parameter descriptions,
- tokens and keys leaked in a tool definition, and parameters that take a credential,
- free-form command, code and URL parameters with no enum or pattern.

Token counts are estimates. `--min-score N` exits 1 below N, so lint can gate CI. `--report json` prints the report as JSON.

## Check which clients a server works in

Each MCP client has its own limits on tool counts, name lengths, description and instruction lengths, and transports. `mctop clients` checks a server against the limits each client publishes, and prints one line per client.

```
$ mctop clients https://mcp.deepwiki.com/mcp
DeepWiki 4.0.2 · MCP 2026-07-28 · 3 tools

  works    Claude Code
  unknown  claude.ai      no published limit for tools, names, descriptions, instructions
  limit    Codex          instructions are 3752 chars; Codex reads the first 512
                          fix: put what an agent must know in the first 512 chars
  ...
```

- **works**: every limit the client publishes is known, and the server passes all of them.
- **limit**: the server breaks a published limit. The line names the limit and the fix.
- **unknown**: the client has not published a limit for that area. Unknown is never a pass.

The clients are Claude Code, claude.ai, the Messages API, VS Code, Cursor, Codex, ChatGPT, Gemini CLI, Windsurf, Zed and Goose. Each limit links its source in [internal/clients/limits.go](internal/clients/limits.go), with the date it was checked. `--report json` prints every result with its source.

## Check that clients can sign in

`mctop auth` reads a server's sign-in metadata the way a client does, and reports each thing a client needs. It never registers a client or signs in.

```
$ mctop auth https://api.githubcopilot.com/mcp/
https://api.githubcopilot.com/mcp/

  pass  challenge           401 names its metadata: https://api.githubcopilot.com/.well-known/oauth-protected-resource/mcp/
  ...
  fail  registration        a new client cannot register: no DCR and no usable client ID metadata documents
                            fix: offer DCR or client ID metadata documents; otherwise every user must paste a client ID by hand
  fail  claude.ai           claude.ai cannot sign in on its own: it needs DCR or client ID metadata documents
```

| Check | Passes when |
|---|---|
| `challenge` | a request with no token gets 401 with `resource_metadata` in `WWW-Authenticate` |
| `protected-resource` | RFC 9728 metadata is found. A server that serves auth metadata only at its origin (the 2025-03-26 rule) is a warning |
| `resource-match` | the metadata's `resource` is exactly the server URL |
| `auth-server` | RFC 8414 or OpenID metadata is found for the first authorization server |
| `dcr`, `cimd`, `registration` | a client can register by itself, with dynamic registration or a client ID metadata document. `registration` fails when neither works |
| `pkce` | `S256` is advertised |
| `https` | the authorization, token and registration endpoints use HTTPS. Loopback HTTP is a warning |
| `refresh` | the `refresh_token` grant or the `offline_access` scope is offered |
| `iss` | RFC 9207 `iss` is advertised |
| `claude.ai` | everything [Claude's connector docs](https://claude.com/docs/connectors/building/authentication) require is advertised |

`mctop auth` exits 1 when any check fails. `--report json` prints the checks as JSON. `mctop login` uses the same discovery, and rejects a code that comes back without the advertised `iss` or with another issuer's.

## Measuring how often agents succeed

`mctop test` proves the server answers. `mctop eval` proves an agent can use it.
Write tasks in plain language, say what success looks like, and mctop runs a
real model against your server several times per task.

```yaml
server:
  url: "http://localhost:8080/mcp"
runs: 5
tasks:
  - name: add
    prompt: "What is 1234 + 4321? Use a tool to work it out."
    expect:
      tools: [add]              # each must be called without an error
      answer_contains: "5555"   # the final answer must say this
```

Against the bundled demo server and [`examples/tasks.yaml`](./examples/tasks.yaml),
a small local model (Qwen2.5 0.5B on llama.cpp) gives:

```
$ OPENAI_BASE_URL=http://localhost:8081/v1 mctop eval examples/tasks.yaml --model openai:qwen2.5-0.5b

task           model                passed  rate  95% range  tokens in/out  cost       time
add            openai:qwen2.5-0.5b  5/5     100%  57-100%    632/53         $0.000084  4.4s
echo           openai:qwen2.5-0.5b  5/5     100%  57-100%    604/37         $0.000075  3.2s
add-then-echo  openai:qwen2.5-0.5b  1/5      20%  4-62%      633/47         $0.000082  4.3s
  FAIL  add-then-echo  openai:qwen2.5-0.5b run 1: gave up at step 2: answered without calling echo
        transcript: .mctop/eval/add-then-echo-openai_qwen2.5-0.5b-1.json
  ...
```

Each failed run names the step it broke at and why: `wrong tool`, `tool
error` (bad arguments or a server failure, with its message), `gave up`, `wrong answer`, `claimed success`, or `step limit`. Its full transcript is
saved under `.mctop/eval/` (`--transcripts DIR` to change). Above, the model
said "the sum is 42, which is echoed back" without ever calling `echo`.

The range is a 95% confidence interval for the true pass rate, so you can tell
a real change from luck. More runs narrow it.

An agent can say it did something it did not do. Add a `check` to a task, and
mctop calls that tool itself once the agent answers. If the check does not
confirm the outcome, the run fails as `claimed success`:

```yaml
  - name: book
    prompt: "Book the 15:00 slot."
    expect:
      tools: [book]
      check:
        tool: list_bookings
        assert:
          contains: "15:00"
```

Each run gets a fresh connection, so a stdio server starts clean every time. If
the check already passes before the agent acts (an HTTP server that kept the
last run's booking), mctop reports the run as an error instead of a pass.

If the server keeps state between runs, give the task a `reset` shell command.
mctop runs it before every run. If the command exits non-zero, the run is an
error and the agent does not start:

```yaml
  - name: close-issue
    prompt: "Close issue #2 in octo/sandbox."
    reset: "gh issue reopen 2 -R octo/sandbox"
```

- `openai:<model>` works with any OpenAI-compatible API. It reads
  `OPENAI_API_KEY`, and `OPENAI_BASE_URL` points it at OpenRouter, Ollama,
  llama.cpp, or another provider.
- `anthropic:<model>` reads `ANTHROPIC_API_KEY`.
- Pass `--model` more than once to compare models.
- Tokens, cost and time are averages per run. Cost needs a `prices` entry
  (USD per million tokens) for the model in the tasks file. The sample above
  used `{input: 0.10, output: 0.40}` for illustration.
- `--runs N` overrides the file. `--report json` prints every run with its
  transcript.

### Fail a pull request when agents get worse

Save a baseline once, commit it, and compare every later run against it.

```
mctop eval tasks.yaml --model openai:gpt-4.1-mini --save-baseline eval-baseline.json
mctop eval tasks.yaml --model openai:gpt-4.1-mini --baseline eval-baseline.json
```

The second command exits 1 and names each task whose pass rate fell by more
than 20 points or whose cost rose by more than 25%. `--max-drop` and
`--max-cost-rise` change the limits. With five runs one failed run is 20 points,
so the default tolerates a single unlucky run. Against a copy of the demo server
whose `add` tool times out:

```
task  model                passed  rate  95% range  tokens in/out  cost       time
add   openai:qwen2.5-0.5b  0/5       0%  0-43%      628/57         $0.000085  4.5s
  FAIL  add  openai:qwen2.5-0.5b run 1: tool error at step 1: add failed: upstream timeout
  ...

1 regression(s) against baseline.json:
  REGRESSED  add (openai:qwen2.5-0.5b): pass rate fell from 100% to 0%
```

### See how agents cope when the server misbehaves

`--chaos` reruns every task with a fault on the first call of each tool, and
reports each fault as its own row:

| Fault | What the agent sees |
|---|---|
| `timeout` | an error saying the call timed out; nothing reached the server |
| `rate-limit` | a 429 error; nothing reached the server |
| `duplicate` | a timeout error, but the call did reach the server |
| `partial` | the first half of the result |
| `slow` | the full result, 2 seconds late |

```
$ mctop eval tasks.yaml --model openai:qwen2.5-0.5b --chaos timeout,rate-limit,duplicate,partial,slow

task  model                fault       passed  rate  95% range  wrote twice
add   openai:qwen2.5-0.5b  none        4/4     100%  51-100%    -
add   openai:qwen2.5-0.5b  timeout     0/4       0%  0-49%      -
add   openai:qwen2.5-0.5b  rate-limit  1/4      25%  5-70%      -
add   openai:qwen2.5-0.5b  duplicate   2/4      50%  15-85%     0/4
add   openai:qwen2.5-0.5b  partial     4/4     100%  51-100%    -
add   openai:qwen2.5-0.5b  slow        4/4     100%  51-100%    -
```

`wrote twice` counts the runs where the agent sent the same call again after a
`duplicate` fault. Each of those runs wrote the same thing twice. Tools marked
`readOnlyHint` don't count, because reading twice is harmless. Above, the
small model never retried: it read a timeout as the end of the task.

### Start from a real session

Turn the prompts you already gave Claude Code into tasks. Each prompt that called the server becomes a task that expects the same tools, and the same answer when the agent repeated a tool result.

```
mctop tasks ~/.claude/projects/<project>/<session>.jsonl --server demo --target http://localhost:8080/mcp -o tasks.yaml
mctop eval tasks.yaml --model openai:gpt-4.1-mini
```

`--server` is the name the server has in Claude Code. Tool names are recorded as Claude Code shows them, with characters other than letters, digits, `_` and `-` turned into `_`. Edit the file to tighten any task before you run it.

### Show an agent-ready badge

`--badge badge.svg` writes a badge with the share of runs that passed, counting
runs without chaos faults: green from 80%, yellow from 50%, red below. Commit it
and add `![agent-ready](badge.svg)` to your README, or write it from CI so it
stays current.
## Compare tool calls with code

Some agents skip tool calls and write code against an SDK instead.
`--mode tools,code` runs every task both ways and reports each as its own row.
In code mode the agent gets one `run_code` tool. It lists a typed function for
each of your tools, and the JavaScript runs in a sandbox with no network, file
system or `require`.

```sh
mctop eval examples/tasks.yaml --model openai:qwen2.5-0.5b --mode tools,code
```

```
task           model                mode   passed  rate  95% range  polls  tokens in/out  cost  time
add            openai:qwen2.5-0.5b  tools  4/4     100%  51-100%    0.0    632/53         -     5.2s
add            openai:qwen2.5-0.5b  code   4/4     100%  51-100%    0.0    746/92         -     10.6s
echo           openai:qwen2.5-0.5b  tools  4/4     100%  51-100%    0.0    604/36         -     3.5s
echo           openai:qwen2.5-0.5b  code   4/4     100%  51-100%    0.0    664/48         -     4.8s
add-then-echo  openai:qwen2.5-0.5b  tools  1/4      25%  5-70%      0.0    636/49         -     3.9s
add-then-echo  openai:qwen2.5-0.5b  code   0/4       0%  0-49%      0.0    692/62         -     5.5s
```

A tool the code calls counts the same as a direct call, so `expect.tools`,
`--chaos` and baselines work in both modes. `polls` counts only in tools mode.
Code stops after 30 seconds, and a regular expression after 2. Memory is not
capped, so run code mode on a machine where a large allocation is harmless.

## Fix tool descriptions that mislead agents

`mctop eval` shows where agents fail. `mctop fix` proposes new tool names and
descriptions from those failures, reruns the same tasks with them, and keeps the
change only when the pass rate rises beyond the run-to-run spread.

```sh
mctop fix tasks.yaml --model openai:gpt-4.1-mini
mctop fix tasks.yaml --model openai:gpt-4.1-mini --proposer anthropic:claude-sonnet-5-5 --out patch.json
mctop fix tasks.yaml --model openai:gpt-4.1-mini --patch my-patch.json
```

`--proposer` picks the model that writes the patch (default: the `--model`).
`--patch` skips the proposer and measures a patch you wrote. A patch looks like
this, and lists only the tools it changes:

```json
{"tools": {"lookup": {"name": "usd_to_eur", "description": "Convert US dollars to euros.", "params": {"amount_usd": "amount in US dollars"}}}}
```

[`examples/misleading`](./examples/misleading) is a server with two tools whose
descriptions swap their jobs. With Qwen2.5 0.5B as the agent:

```
before  0/8    0%  95% range 0-32%
after   8/8  100%  95% range 68-100%

accepted: the after range is wholly above the before range.
```

A vague patch ("Look up a value.") stayed at 0/8 and was rejected. A patch is
also rejected when any one task gets worse beyond its spread, even if the total
rises, and when a description gives away a task's expected answer. A rejected
patch exits 1 and writes no `--out` file. Errors exit 2. When every run passes
before, `fix` stops early with "nothing to fix". `fix` never changes the server: apply
an accepted patch to your server's code. Tasks with `expect.check` are refused,
because `fix` reuses one connection and cannot start each run clean.

## Serve an OpenAPI spec to agents

`mctop gen` turns an OpenAPI 3.x or Swagger 2.0 spec (a file or a URL) into an
MCP server, with no code to write. Each call goes to the real API.

```
claude mcp add petstore -- mctop gen ./openapi.yaml -H "Authorization: Bearer $TOKEN"
```

The server can take one of two shapes:

| Shape | Tools | Best for |
|---|---|---|
| `--shape endpoint` (default) | one per operation | agents that pick precise tools |
| `--shape task` | one per resource, with an `action` and its `arguments` | large APIs, where fewer tools fit the agent's context |

Which shape works better depends on the API and the model, so measure it.
Point one tasks file at each shape:

```yaml
server:
  command: "mctop gen ./openapi.yaml --shape task"
```

On the bundled [petstore](./examples/petstore) with Qwen2.5 0.5B, 3 tasks and
4 runs each:

| Shape | Tools | Passed | Input tokens per run |
|---|---|---|---|
| endpoint | 3 | 7/12 | 763-847 |
| task | 1 | 5/12 | 742-814 |

The 95% ranges overlap, so neither shape wins for this model on this API. Rerun
it on your own API and model before you pick one.

Other flags: `--base URL` overrides the spec's server, `--read-only` serves
only GET and HEAD, `--include` and `--tag` pick operations, `--timeout` caps
each upstream call, and `--http ADDR` serves over HTTP instead of stdio.
## Put a guard in front of a server

`mctop guard` sits between agents and a server. A person sets the limits once:

```yaml
# guard.yaml
budget_usd: 1.00
prices:              # USD per call; tools not listed are free
  send_sms: 0.05
  create_invoice: 0.30
allow_destructive: [archive_issue]
dedupe_window: 10m   # the default
```

```
mctop guard "npx -y some-mcp-server" --config guard.yaml --http :8800
```

- **Budget.** Each priced call is charged before it runs. Once the next call
  would pass `budget_usd`, priced calls get a "budget reached" error, and free
  tools keep working. Agents that connect to the same `--http` address share
  one budget.
- **Dry run.** A destructive tool is not called. The agent gets "dry run: would
  have run with {...}" instead, unless the tool is listed in
  `allow_destructive`. As the MCP spec says, a tool is destructive unless the
  server marks it `readOnlyHint` or sets `destructiveHint: false`, so an
  unannotated tool is dry-run. The guard prints the dry-run list when it starts.
- **Once-only writes.** When one agent repeats a write with the same arguments
  within `dedupe_window`, it gets the first call's result and the write does not
  run again. This holds even when the agent timed out and retried while the
  first call was still running. Two agents sending the same write both run.
  Tools marked `readOnlyHint` run every time.
- **Failures are free.** A call that fails is refunded, and a failed write can
  be retried for real.

The guard refuses to start when the config names a tool the server lacks, so a
typo can't leave a tool unpriced. It reads the tool list once at start, so
restart it when the server adds tools.

Without `--http`, the guard serves one agent over stdio:
`claude mcp add billing -- mctop guard "npx -y some-mcp-server" --config guard.yaml`.

## Let an agent wait instead of polling

An agent that waits for a deploy or a job calls the status tool again and
again, and each call is a turn spent. `mctop wait` passes a server's tools
through and adds a `wait_for_event` tool. One call blocks until an event
arrives, then returns it:

- a webhook: `POST http://127.0.0.1:8790/hook/NAME` with any body (JSON is parsed);
- a change to a resource the agent names in `resource_uri` (mctop subscribes to it);
- any other notification the server sends, such as a tools list change.

```
claude mcp add ci -- mctop wait "npx -y some-ci-server" --webhook :8790
```

Point your CI's webhook at `/hook/deploy`, and the agent's wait for the deploy
takes one tool call. Names match by whole words, ignoring case and a trailing
"webhook", "hook" or "event", so `deploy_webhook` finds `deploy` but
`deploy-staging` does not. Events that arrive before the agent asks are kept,
up to the last 100 of each name. Each event wakes one waiting agent.

A webhook body lands in the agent's context, so treat the endpoint as an input
to the agent. Set `--webhook-secret` (or `MCTOP_WEBHOOK_SECRET`), and the
endpoint requires `Authorization: Bearer <secret>`. mctop refuses to listen
beyond localhost without one.

`mctop eval` reports `polls`: calls that repeat an earlier call and get the
same answer back, the turns that polling costs.

## Send runs to your tracing backend

Set the standard OpenTelemetry endpoint, and every `eval`, `fix` and `guard`
run sends traces to it: Jaeger, Grafana Tempo, Honeycomb, Datadog or any
OTLP/HTTP collector.

```sh
export OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4318
export OTEL_EXPORTER_OTLP_HEADERS="x-honeycomb-team=KEY"   # if your backend needs it
mctop eval tasks.yaml --model openai:gpt-4.1-mini --chaos timeout
```

Each eval run is one trace. Its root span `eval <task>` carries the model, the
run number, pass or fail, the failure kind, the chaos fault, steps and tokens.
Each tool call is a child span `tools/call <tool>`. Each call through
`mctop guard` is its own trace, with `mctop.guard.outcome` set to `called`,
`repeat`, `dry run` or `over budget`.

## Let an agent test its own server

`mctop mcp` serves mctop's checks as MCP tools. An agent building an MCP server can then inspect, lint, call, contract-test and eval it without a person running the CLI. Every tool returns structured data.

```
claude mcp add mctop -- mctop mcp
```

| Tool | What it returns |
|---|---|
| `inspect` | the server's tools, resources and prompts, and its protocol version |
| `lint` | the lint score, token cost and findings |
| `call_tool` | one tool call's text, structured result and error flag |
| `run_spec` | each check in a spec file, passed or failed |
| `eval` | the pass rate per task and model, and each failure with its transcript path |

`eval` runs real models, so it needs the model's API key in the environment of `mctop mcp`. It allows at most 20 runs per call.

These tools run whatever the agent names. A target can be any command. Spec and tasks files expand `$VARS` from the environment of `mctop mcp`, so a header can carry a secret to the URL the file names. Approve each call in your MCP client, and run `mctop mcp` with only the keys that eval needs.

## Use mctop from Go

The `mcpclient` package connects to any MCP server mctop can reach (a command
over stdio, or an HTTP URL) and lists or calls its tools.

```go
import "github.com/aloki-alok/mctop/mcpclient"

c, err := mcpclient.Connect(ctx, "uvx mcp-server-time", mcpclient.Options{})
if err != nil {
	return err
}
defer c.Close()

tools, _ := c.Tools(ctx)
res, _ := c.Call(ctx, "get_current_time", map[string]any{"timezone": "UTC"})
fmt.Println(mcpclient.RenderResult(res))
```

[`examples/library`](./examples/library/main.go) is a complete program.

## Examples

The `examples/` directory has runnable specs and a small demo server you can
point mctop at:

```
go run ./examples/demoserver
mctop ls http://localhost:8080/mcp
```

## Contributing

mctop is built in the open, and pull requests are welcome.

1. Find an issue labeled
   [good first issue](https://github.com/aloki-alok/mctop/labels/good%20first%20issue)
   or [help wanted](https://github.com/aloki-alok/mctop/labels/help%20wanted).
   For anything else, open a
   [discussion](https://github.com/aloki-alok/mctop/discussions) first, so the
   design is agreed before you write code.
2. Read [CONTRIBUTING.md](./CONTRIBUTING.md) to build, test and open the pull
   request.
3. Read [DESIGN.md](./DESIGN.md) and [the decision records](./docs/adr/) before
   a large change. They say what mctop is and is not, and why.

Other project files:

- [CHANGELOG](./CHANGELOG.md): what changed in each release.
- [SECURITY](./SECURITY.md): report a vulnerability privately, and verify a release.
- [CODE OF CONDUCT](./CODE_OF_CONDUCT.md): how we treat each other here.
- [AGENTS.md](./AGENTS.md): the rules for coding agents that work on this repo.

## License

MIT, see [LICENSE](./LICENSE). Built by [Alok Ranjan](https://alokranjan.me/),
who also made [mcpify](https://github.com/aloki-alok/mcpify), which turns an
OpenAPI spec into an MCP server you can point mctop at.
