# 4. Results keep the server's key order

## Context

`json.Unmarshal` into a Go map loses key order. Servers order fields on purpose: id first, then name, then the rest.

## Decision

The TUI decodes results into its own ordered `object` type (`internal/tui/json.go`). Columns and rows follow the payload's order.

## Consequences

The result view needs its own small JSON decoder on top of `json.Decoder` tokens.
