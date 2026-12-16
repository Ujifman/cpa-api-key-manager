# Spec Delta

## Purpose

Administrators can manage access and labels for native CPA keys without reissuing secrets.

## ADDED Requirements

### Requirement: Suspending access

The plugin MUST reject new protected requests using a disabled key through every native key transport.

#### Scenario: Blocking and restoring access
- **WHEN** the operator disables a key and restarts CPA
- **THEN** the plugin rejects the key until the operator explicitly enables it again and other valid keys continue to work

#### Scenario: Removal
- **WHEN** a key disappears from `access.api-keys`
- **THEN** its label and previous state grant no access

### Requirement: Server-side labels

The plugin MUST let administrators set, change and clear labels regardless of key status.

#### Scenario: Another browser
- **WHEN** the operator saves a label, restarts CPA and opens the tab in another browser
- **THEN** the tab shows the label and masked key without revealing the full secret

#### Scenario: Failed save
- **WHEN** the plugin fails to persist an attempt to enable a key
- **THEN** the key stays blocked and the operator receives an error
