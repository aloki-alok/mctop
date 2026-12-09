# 5. Required arguments come first in a form

## Context

A tool's input schema is a JSON object, so its properties arrive in no guaranteed order.

## Decision

`toolArgs` lists required parameters first, in the order of the schema's `required` list, then the rest alphabetically.

## Consequences

The order is stable between runs, and the fields a call needs are at the top.
