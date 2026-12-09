# Security policy

## Report a vulnerability privately

Do not open a public issue for a security problem.

1. Go to the [Security tab of this repo](https://github.com/aloki-alok/mctop/security).
2. Select **Report a vulnerability**.
3. Describe the problem, the mctop version (`mctop version`), and the steps to reproduce it.

You get a first reply within 7 days. A confirmed problem gets a fix in a new release and a published advisory that credits you, unless you ask not to be named.

## Supported versions

Only the latest release gets security fixes. `mctop upgrade` moves you to it.

## Verify a release

Each release from v0.17.0 on has a signed `checksums.txt` and an SBOM (`.sbom.json`) for every archive. The signature is a keyless Sigstore bundle, tied to this repo's release workflow.

1. Download your archive, `checksums.txt` and `checksums.txt.sigstore.json` from the [releases page](https://github.com/aloki-alok/mctop/releases).
2. Check the signature with [cosign](https://docs.sigstore.dev/cosign/system_config/installation/):

   ```
   cosign verify-blob checksums.txt \
     --bundle checksums.txt.sigstore.json \
     --certificate-identity-regexp '^https://github.com/aloki-alok/mctop/\.github/workflows/release\.yml@refs/tags/v' \
     --certificate-oidc-issuer https://token.actions.githubusercontent.com
   ```

3. Check your archive against the signed list: `sha256sum --ignore-missing -c checksums.txt`.

## What counts

mctop runs on your machine and talks to MCP servers you choose. These are in scope:

- A server response that makes mctop run code, write files, or leak data outside what you asked for.
- A cached OAuth token that another local user or another server can read.
- A spec file or recording that writes a secret in plain text.
- The install script or `mctop upgrade` installing a binary that did not come from a release of this repo.

A malicious MCP server that returns misleading tool output is not a mctop bug, unless mctop acts on that output by itself.
