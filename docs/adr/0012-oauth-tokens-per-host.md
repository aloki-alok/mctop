# 12. Cache OAuth tokens per host

## Context

An MCP server's endpoint (`https://host/mcp`) and its origin (`https://host`) are the same login.

## Decision

The token cache keys credentials by host (`hostKey` in `internal/oauth/store.go`), not by full URL.

## Consequences

One `mctop login` covers every path on that host. Two servers on one host share a token.
