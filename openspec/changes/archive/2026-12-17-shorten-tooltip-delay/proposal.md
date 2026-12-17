# Proposal

## Why

Waiting three seconds for a tooltip slows down administrators who need to check what a control does.

## What Changes

Show help after one second of continuous hover or keyboard focus. Keep the timer running while the pointer moves within a control. Dismiss help on Escape or pointer cancellation and ignore touch input.

## Capabilities

### New Capabilities

### Modified Capabilities

- `cpa-api-key-manager` covers the one-second delay and how moving between controls affects it.

## Impact

The change affects the embedded interface in `src/ui.html` and its browser tests. The management API and stored settings stay unchanged.
