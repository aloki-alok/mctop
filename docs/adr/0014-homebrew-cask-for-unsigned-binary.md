# 14. The Homebrew cask strips the quarantine flag

## Context

mctop's macOS binary is not notarized. Gatekeeper blocks a quarantined, unsigned binary with a prompt most users cannot get past. Homebrew deprecated Ruby `postflight` blocks in casks.

## Decision

The goreleaser cask runs `xattr -dr com.apple.quarantine` on the staged binary in a `post.install_steps` hook.

## Consequences

`brew install aloki-alok/tap/mctop` runs without a prompt. Notarizing the binary would remove the need for this.
