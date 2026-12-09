# 15. A personal access token publishes the cask

## Context

The release job pushes the cask to `aloki-alok/homebrew-tap`, another repository. The job's `GITHUB_TOKEN` can only write to the repository it runs in.

## Decision

The release job passes a personal access token with write access to the tap, from the `HOMEBREW_TAP_GITHUB_TOKEN` repository secret.

## Consequences

If that token expires or is revoked, the release still publishes binaries, but the cask step fails and the tap keeps the old version.
