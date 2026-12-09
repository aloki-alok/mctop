# 8. Only request resources and prompts a server advertises

## Context

A server that exposes only tools answered `resources/list` and `prompts/list` with Bad Request. Over Streamable HTTP that error tore down the session, so every later `tools/call` failed (commit 6614ceb, 2026-06-20).

## Decision

`ls` and the TUI call `resources/list` and `prompts/list` only when the server's initialize result advertises those capabilities (`HasResources`, `HasPrompts` in `mcpclient`).

## Consequences

A server that serves resources without advertising them shows none. That server is breaking the spec.
