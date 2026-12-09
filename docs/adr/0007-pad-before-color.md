# 7. Pad plain text before coloring it

## Context

ANSI color codes count as characters to `fmt` width padding, so a colored cell pushes its column out of line.

## Decision

Aligned output (`quickstart` in `main.go`, `printSection` in `internal/cli/ls.go`) pads the plain text first, then colors the padded string.

## Consequences

Columns line up on a color terminal and when piped. The eval table has no color at all for the same reason.
