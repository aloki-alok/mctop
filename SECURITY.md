# Security policy

## Report a vulnerability privately

Do not open a public issue for a security problem.

1. Go to the [Security tab of this repo](https://github.com/aloki-alok/mctop/security).
2. Select **Report a vulnerability**.
3. Describe the problem, the mctop version (`mctop version`), and the steps to reproduce it.

You get a first reply within 7 days. A confirmed problem gets a fix in a new release and a published advisory that credits you, unless you ask not to be named.

## Supported versions

Only the latest release gets security fixes. `mctop upgrade` moves you to it.

## What counts

mctop runs on your machine and talks to MCP servers you choose. These are in scope:

- A server response that makes mctop run code, write files, or leak data outside what you asked for.
- A cached OAuth token that another local user or another server can read.
- A spec file or recording that writes a secret in plain text.
- The install script or `mctop upgrade` installing a binary that did not come from a release of this repo.

A malicious MCP server that returns misleading tool output is not a mctop bug, unless mctop acts on that output by itself.
