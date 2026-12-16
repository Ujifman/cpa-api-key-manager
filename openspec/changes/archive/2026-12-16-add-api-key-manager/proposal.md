## Why
Operators need to suspend access temporarily without replacing a key and identify its owner from any browser.

## What Changes
- Add a native CPA plugin with a Russian management tab.
- Check native keys before processing requests. Store labels and blocked status on the server.

## Capabilities
### New Capabilities
- `api-key-manager` manages access and labels for client keys.

### Modified Capabilities

## Impact
The plugin takes the exclusive client authentication slot in CPA v8.1.27. It needs access to the local configuration file and a persistent data directory.
