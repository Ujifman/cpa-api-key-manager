# Design
## Context
CPA passes headers and query parameters to `frontend_auth.authenticate`. The built-in provider can accept a key after another provider rejects it.

## Goals / Non-Goals
The design covers one CPA process with a local `config.yaml`. CPA retains control of key issuance. Existing connections stay open.

## Decisions
Use an exclusive provider and read `access.api-keys` from CPA's file. Deny access on read failures. Identify each key by its SHA-256 digest. Under a lock, write JSON to a temporary file and rename it. Update fields independently to preserve a block when editing a label. Serve the UI as a CPA resource and data through the Management API.

## Risks / Trade-offs
Unloading the plugin restores CPA's built-in checks. WebSocket requires authentication to be enabled. The state directory needs persistent storage and a single writer.
