# 9. A recording holds no secrets

## Context

`mctop record` writes a spec meant to be committed. The headers mctop sends can hold a bearer token, either passed with `-H` or injected from the OAuth token cache.

## Decision

The recorder sees only the headers the user passed, captured before the token cache adds `Authorization`. Their values are written as `$NAME` environment references. A cached OAuth token is this machine's session, not part of the server's contract.

## Consequences

A recorded spec is safe to commit. To replay it against an OAuth server, run `mctop login` first, or export the referenced variables. `TestRecorderRedactsHeaders` covers the redaction.
