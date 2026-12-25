# Changelog

Each release, newest first. Full notes and binaries are on the [releases page](https://github.com/aloki-alok/mctop/releases).

## Unreleased

- `mctop try <target>` runs your own Claude Code against a server and names the step that breaks. When a request gets the wrong answer, it tries the fix and says if Claude Code then connects. It needs no API key, no Claude login and no model call.
- A server that fails to start now shows its own last error line, such as "API_KEY is not set", in place of only "EOF".
- The `heavy-tool` fix no longer says to move text into parameter descriptions, because that saves no tokens.

## v0.25.0 (2026-12-25)

- Token counts now cover only what apps usually pass to the model: each tool's name, description and input schema. The old count also included output schemas, annotations and icons, so it ran high. GitHub's server went from about 52,758 tokens to 12,605. Fewer tools get `heavy-tool` and `heavy-tool-list`, so some scores go up.

## v0.24.0 (2026-12-25)

- A GitHub Action scores your server on each pull request, fails the build below a score you set, and can keep one comment with the result.
- mctop is listed in the official MCP registry as `io.github.aloki-alok/mctop`. Each release adds `mctop.mcpb`, one bundle for macOS, Windows and Linux that runs `mctop mcp`.

## v0.23.1 (2026-12-23)

- `mctop login` works with servers that write their address with or without the final slash, such as `https://mcp.vercel.com`.
- `mctop auth` no longer fails those servers. A server that names a wider address than its own (Airtable, DigitalOcean) now gets a warning instead of a failure, because the official SDKs accept it (#105).

## v0.23.0 (2026-12-23)

- Each release now ships the scoring engine as WebAssembly (`engine.wasm`), so a web page can score an MCP server with the same rules as `mctop lint`. It is listed in the signed checksums.
- Long number IDs in `mctop call` arguments keep every digit (#103).
- Go API: `Client.Icons()` returns the logos a server advertises.

## v0.22.4 (2026-12-12)

- Tab completion for bash, zsh and fish: `mctop completion <shell>`. Thanks to @flaviomartil for the first outside contribution (#92).
- The installer and Homebrew set completion up for you. The installer only adds files where each shell already looks, and never edits your shell config. Set `MCTOP_NO_COMPLETIONS=1` to skip it.

## v0.22.3 (2026-12-12)

- Tools that take no arguments work. Servers built on the TypeScript SDK used to reject the call with "expected record, received null".
- Images, audio and resource links print as one line (`[image image/png, 3.9 KB]`, `link: Name <uri>`) instead of base64 JSON, in `mctop call`, the TUI and eval.
- `mctop call` shows live progress (`2/3  Gathering sources`) while a slow tool runs, then clears it before the result.
- `mctop ls` lines names up with their descriptions, gives long resource URIs their own line, and fits descriptions to the terminal width.
- `mctop test` still counts image and audio bytes toward the reply token budget.

## v0.22.2 (2026-12-12)

- MCP App resources (`ui://`, HTML) show as highlighted source with every line kept, instead of broken text. JS, CSS, XML and YAML resources do too, and plain text keeps its line breaks.
- A string argument such as `240` or `02139` is sent as text, in the form and in `mctop call`. It used to go out as a number, so servers rejected the call.
- Form fields show their description and what to type.
- Markdown results use the mctop colors in dark and light terminals.
- Resources are listed by name, and the protocol trace wraps long lines.
- Workflows are pinned by commit and scanned by CodeQL.

## v0.22.1 (2026-12-12)

- Fixes 22 known vulnerabilities that mctop's code reached, by building with Go 1.26.12 and updated `golang.org/x/net` and `goldmark`. Most were in Go's HTTP and TLS code. Run `mctop upgrade`.
- `mctop help <command>`, `mctop <command> --help` and `-h` show that command's flags and examples. `mctop help` groups commands by task.
- A mistyped command gets a suggestion (`did you mean "mctop test"?`) instead of an error about a missing program.
- After `mctop login`, mctop says what to run next.
- The installer warns when an older mctop, such as a Homebrew one, runs first on your PATH.
- The README is a short front page. The full reference moved to [docs/guide.md](./docs/guide.md).
- New contributor guide, issue forms, and Discussions for questions.

## v0.22.0 (2026-12-12)

- `mctop auth <url>` shows whether clients can register and sign in to an OAuth server: dynamic registration, client ID metadata documents, PKCE, HTTPS endpoints, refresh tokens, RFC 9207 `iss`, and a claude.ai verdict from Claude's published requirements.
- `mctop login` works on servers whose sign-in metadata sits under the MCP path or whose issuer has a path, and on servers that use the 2025-03-26 origin rule.
- `mctop login` rejects a code with a missing or wrong RFC 9207 `iss`, and refuses a token for a resource that is not the server.
- `mctop mcp` adds a `check_auth` tool, so agents can run the same sign-in checks.
- The terminal UI uses the mctop.org colors, in dark and light terminals.

## v0.21.0 (2026-12-11)

- `mctop clients <target>` shows which MCP clients a server works in: Claude Code, claude.ai, the Messages API, VS Code, Cursor, Codex, ChatGPT, Gemini CLI, Windsurf, Zed and Goose. Each line is works, the limit it breaks with a fix, or unknown when the client publishes no limit. Every limit links its source.
- `mctop lint` flags tool names outside the spec format, input and output schemas that are not valid JSON Schema 2020-12 or have a `$ref` that does not resolve, the deprecated logging capability and HTTP+SSE transport, and an `anthropic/maxResultSizeChars` over 500,000.
- `mctop test` checks how a server behaves on every run: bad arguments must come back as tool errors, resource links must open, the tool list must match on a second connection, and a local server must refuse a foreign `Origin`. Turn any check off under `checks:`.
- `mctop guard --http` and `mctop wait --http` speak MCP 2026-07-28 to current clients and 2025-11-25 to older ones on the same endpoint, and refuse requests from non-local web origins.
- `wait_for_event` on a 2026-07-28 server fails at once on a resource it cannot read, instead of waiting out its timeout.
- `mctop mcp` no longer advertises the deprecated logging capability.

## v0.20.0 (2026-12-11)

- mctop connects to, tests and lints servers on MCP 2026-07-28, the revision with no `initialize` handshake and no session ids. Servers on older revisions still connect.
- `mctop lint` flags servers still on 2025-11-25 or older as `old-protocol`.
- `mctop test` fails a reply that was cut off in place or runs over 10,000 tokens, the size where Claude Code starts warning. Raise the budget per call with `assert.max_tokens`.
- `mctop lint` warns when a "get" or "read" tool has no way to ask for less data, such as a page, a range or a field list.

## v0.19.0 (2026-12-10)

- `mctop lint` flags prompt injection, data exfiltration, hidden Unicode, leaked secrets, credential parameters, and command and URL inputs with no limits.
- `expect.check` in eval tasks calls a tool after the run and fails the run when the server's state is wrong, even if the agent claimed success.
- `mctop eval --chaos timeout,rate-limit,duplicate,partial,slow` shows how agents cope when the server misbehaves, including writes that land twice.
- `mctop guard <target>` sits in front of a server with a spend budget, dry runs for tools that can change or delete data, and once-only writes.
- `mctop gen <openapi.yaml>` serves an OpenAPI spec as an MCP server, with one tool per endpoint or per task.
- `mctop wait <target>` adds a `wait_for_event` tool that returns when a webhook arrives or the server reports a change, so agents stop polling. Eval reports `polls`.
- `mctop fix <tasks.yaml>` proposes clearer tool names and descriptions from eval failures, and keeps them only when agents pass beyond the run-to-run spread. `--patch` measures a patch you wrote.
- `mctop eval --mode tools,code` compares direct tool calls with JavaScript written against a typed SDK, in a sandbox.
- `mctop eval --badge badge.svg` writes an agent-ready badge for your README.
- Eval, chaos, fix and guard runs send OpenTelemetry traces when `OTEL_EXPORTER_OTLP_ENDPOINT` is set.
- The `mctop mcp` server gains a `fix` tool, and its `eval` tool takes `chaos` and `modes`.

## v0.18.0 (2026-12-10)

- `mctop lint <target>` scores a server's tool list out of 100 for agents in seconds, with no API key. Each finding names its tool and a fix. `--min-score` gates CI.
- `mctop mcp` serves mctop's checks as MCP tools (`inspect`, `lint`, `call_tool`, `run_spec`, `eval`), so an agent can test the server it is building. Add it with `claude mcp add mctop -- mctop mcp`.
- `mctop tasks <session.jsonl>` turns a Claude Code session into eval tasks, so you start from prompts you already ran.
- `ls`, the TUI, `test` and `eval` now see every tool, resource and prompt on servers that paginate their lists.
- Long styled lines and CJK text wrap correctly in the result view.

## v0.17.1 (2026-12-09)

- `mctop eval tasks.yaml --model provider:name` runs real agents against your server and reports each task's pass rate with a 95% range. It works with any OpenAI-compatible API and with Anthropic.
- Each failed eval run names the step it broke at (wrong tool, tool error, gave up, wrong answer, step limit) and saves its transcript.
- Eval reports tokens, cost and time per task and model.
- `mctop eval --baseline` exits 1 when a task's pass rate drops or its cost jumps, so it can gate a pull request.
- Other Go programs can import the MCP client as `github.com/aloki-alok/mctop/mcpclient`.
- `mctop test` fails when a tool's input schema changes, and names the field that moved. Pin schemas under `expect.schemas`.
- `mctop record` pins the schema of every tool you called.
- mctop moved to [aloki-alok/mctop](https://github.com/aloki-alok/mctop). Install with `go install github.com/aloki-alok/mctop@latest` or `brew install aloki-alok/tap/mctop`.
- Added a security policy, this changelog, and a code of conduct.
- Releases are signed with cosign and ship an SBOM per archive.

## v0.16.0 (2026-08-13)

- `mctop record <target>` saves a live session as a test spec.
- Prompts with arguments open a fill-in form.
- Wide tables keep the columns that identify a row.
- `mctop version` reports the real version in `go install` builds.

## v0.15.0 (2026-06-28)

- Install with `curl -fsSL https://mctop.org/install | sh`.
- The module path moved to `github.com/mctop-org/mctop`.
- Homebrew cask at `mctop-org/tap/mctop`.

## v0.14.0 (2026-06-27)

- Argument forms show a schema's enum, default, and format.
- Search matches item descriptions too.
- A form will not submit with an empty required argument.

## v0.13.2 (2026-06-22)

- Resource and prompt bodies render as formatted markdown.

## v0.13.1 (2026-06-21)

- The TUI gives up on a stalled server instead of freezing.

## v0.13.0 (2026-06-21)

- Protocol trace overlay in the TUI, opened with `T`.
- CI runs vet, tests, and a build on every push.
- MIT license file.

## v0.12.0 (2026-06-20)

- Tool results show their most structured form.

## v0.11.0 (2026-06-20)

- Envelope results (`{status, data: [...]}`) navigate as row lists. Wide tables are capped.

## v0.10.0 (2026-06-20)

- An array of objects renders as a selectable table. Open a row for its detail view.

## v0.9.0 (2026-06-20)

- Results render as a readable insight view, not only pretty JSON.

## v0.8.1 (2026-06-20)

- Heavy results no longer break the terminal.

## v0.8.0 (2026-06-20)

- Results lay out by shape: tables for lists, aligned keys for objects.

## v0.7.0 (2026-06-20)

- Pretty JSON results with a raw toggle. Copy a result with `y`. Vim mode toggle.

## v0.6.0 (2026-06-20)

- New navigation keys and a help overlay.
- Resources and prompts load only when the server offers them.

## v0.5.0 (2026-06-19)

- Redesigned TUI that fills the terminal.

## v0.4.0 (2026-06-19)

- `mctop upgrade` updates mctop in place.

## v0.3.0 (2026-06-19)

- Interactive TUI: browse tools, resources, and prompts, call tools from a form, and search with `/`.

## v0.2.0 (2026-06-19)

- OAuth login with `mctop login` and `mctop logout`.
- Colored `ls` and test output.

## v0.1.0 (2026-06-19)

- First release: `ls`, `call`, `test`, auth headers, and the install script.
