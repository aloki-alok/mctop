# 3. Prompt arguments stay strings

## Context

Tool arguments in the form are parsed as JSON, so `5` becomes a number. The MCP spec types every prompt argument as a string.

## Decision

`collectStringArgs` passes prompt form values through as typed. `5` stays `"5"`. Blank fields are left out, like tool arguments.

## Consequences

Prompt and tool forms share one form, but collect their values two ways.
