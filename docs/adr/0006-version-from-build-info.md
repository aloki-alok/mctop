# 6. Report the module version in go install builds

## Context

Release builds get their version from goreleaser ldflags. A `go install github.com/aloki-alok/mctop@vX.Y.Z` build gets no ldflags, so it reported `0.0.0-dev`. That made a stale binary on PATH hard to spot.

## Decision

`resolveVersion` uses the ldflags value when set, then the module version Go embeds in the build info.

## Consequences

`mctop version` is correct for release binaries and for `go install` builds. A build from a local checkout still reports `0.0.0-dev`.
