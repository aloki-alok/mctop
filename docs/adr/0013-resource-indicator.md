# 13. Bind OAuth tokens to the MCP server

## Context

The [MCP authorization spec](https://modelcontextprotocol.io/specification/2025-06-18/basic/authorization#resource-parameter-implementation) requires clients to send the RFC 8707 `resource` parameter, so a token issued for one server cannot be replayed against another.

## Decision

`mctop login` sends `resource=<server URL>` on both the authorization and the token request.

## Consequences

An authorization server that rejects unknown parameters fails the login. That server is breaking the spec.
