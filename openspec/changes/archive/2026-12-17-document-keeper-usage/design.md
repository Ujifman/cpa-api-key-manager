# Design

## Context

CPA records the authentication provider even when the client presents the same API key.

## Goals / Non-Goals

Explain the effect on Keeper without changing authentication or usage reporting.

## Decisions

Place the explanation before optional label sync because the split also occurs with sync disabled.

## Risks / Trade-offs

Describe the upstream proposal separately from current behavior so readers do not expect a historical migration.
