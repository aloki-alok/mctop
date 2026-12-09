# 2. Copy to the clipboard through the render frame

## Context

`y` copies a result with an OSC52 escape sequence, which also works over SSH. Writing that sequence to stdout directly races bubbletea, which owns the terminal output.

## Decision

A pending copy is stored on the model and prefixed to the next rendered frame. The next key press clears it.

## Consequences

The sequence goes out through bubbletea's own writer, exactly once. Whether the terminal applies it depends on the terminal: some gate OSC52 behind a setting.
