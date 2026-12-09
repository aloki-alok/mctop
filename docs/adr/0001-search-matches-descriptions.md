# 1. Search matches tool descriptions, not only names

## Context

People often remember what a tool does, not what it is called. A search that only matched names missed the tool they wanted.

## Decision

The `/` search in the TUI matches an item's name and its description (`visibleItems` in `internal/tui/tui.go`).

## Consequences

A query can return items whose names do not contain it. `TestSearchMatchesDescription` covers this.
