# 11. Bound the TUI's connect by wall clock

## Context

The SDK detaches the context passed to `Connect` for the transport's own requests, so a live session outlives a connect deadline (see [go-sdk v1.6.1, mcp/streamable.go:1589-1598](https://github.com/modelcontextprotocol/go-sdk/blob/v1.6.1/mcp/streamable.go#L1589-L1598) for the standalone stream). The TUI passed its long-lived session context to `Connect` with no deadline. A server that accepted the connection but never answered the handshake froze the TUI with no feedback (commit 2d6102c, 2026-06-22).

## Decision

The TUI runs `Connect` in a goroutine and races it against a timer. On timeout it prints an error and exits. One context lives for the whole session and is cancelled only on exit, so in-session calls are not cut off by the connect timeout.

## Consequences

A stalled server costs at most the dial timeout. A goroutine stuck in a stalled handshake is abandoned, which is fine for a process that is about to exit.
