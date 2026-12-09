# 10. Record refuses to overwrite a spec, before the session starts

## Context

A spec is often hand-sharpened after recording. Recording over it would destroy that work, and finding out only at the end of a session wastes the session.

## Decision

`mctop record -o FILE` exits before connecting when FILE exists.

## Consequences

To re-record, delete or rename the old spec first.
