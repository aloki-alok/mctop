# 16. Judge sign-in readiness from metadata only

## Context

A server builder wants to know if clients, claude.ai most of all, can sign in. A real sign-in needs a browser and a person. Registering a test client would write to someone else's authorization server.

## Decision

`mctop auth` reads only the 401 challenge, the protected resource metadata and the authorization server metadata. The claude.ai verdict comes from the requirements in [Claude's connector auth docs](https://claude.com/docs/connectors/building/authentication), checked 2026-12-12. A server that uses the 2025-03-26 rule (auth metadata at the server origin) gets a warning, not a failure, because it works in clients today. A `resource` above the server URL, such as the bare origin, also gets a warning: Claude's docs ask for an exact match, but the official TypeScript and Python SDKs accept it (checked 2026-12-23).

## Consequences

A pass means the metadata allows sign-in, not that a sign-in was tried. A fail means claude.ai cannot sign in on its own. A server can still work in claude.ai with a client ID that is registered by hand, which is how directory connectors such as GitHub work. A server that advertises DCR but rejects claude.ai's callback URL still passes.
