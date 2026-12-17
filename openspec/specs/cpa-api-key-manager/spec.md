# cpa-api-key-manager Specification

## Purpose

Administrators can manage access and labels for native CPA keys without reissuing secrets.

## Requirements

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

### Requirement: State directory

The plugin MUST select the first nonempty value from `CPA_API_KEY_MANAGER_DATA_DIR`, the instance setting `data-dir`, and `<plugins.dir>/data/api-key-manager`. The plugin root defaults to `plugins` relative to the CPA working directory. The configuration path comes from `CPA_API_KEY_MANAGER_CONFIG`, the CPA config argument, or `config.yaml`, in that order.

#### Scenario: Explicit path
- **WHEN** the data directory environment variable is set
- **THEN** the plugin reads and saves `state.json` in `CPA_API_KEY_MANAGER_DATA_DIR`

### Requirement: Linux release archives

Each release MUST provide separate ZIP archives for Linux `amd64` and `arm64`.

#### Scenario: Tagged release
- **WHEN** the release workflow builds a valid version tag
- **THEN** the plugin reports the version from the tag
- **AND** each archive contains the shared library for its target architecture and `install.sh` in the same directory

### Requirement: Installation into a running CPA service

The installer MUST accept the library next to the script, display the data directory and request confirmation before restarting the service.

#### Scenario: Live installation
- **WHEN** the installer copies the library and CPA loads it after activation in YAML without an environment change
- **THEN** the installer leaves the service running

#### Scenario: Replacing a loaded library
- **WHEN** the installer replaces a different build at the same path
- **THEN** it restarts CPA and checks that the new build is loaded

#### Scenario: Suggested directory
- **WHEN** the service has no configured path
- **THEN** the installer suggests the absolute path of `<plugins.dir>/data/api-key-manager`

#### Scenario: Upgrade
- **WHEN** the service specifies a data path
- **THEN** the installer suggests the current path

#### Scenario: Empty input
- **WHEN** the operator presses Enter at the directory prompt and confirms installation
- **THEN** the plugin uses the displayed path and other plugins keep their settings
- **AND** choosing the automatic path does not set a data directory environment variable

#### Scenario: Startup failure
- **WHEN** the service fails to start after installation
- **THEN** the installer restores the previous files and retries service startup

### Requirement: Remembering browser sign-in

The tab MUST persist the management key only after a successful sign-in in a secure context and only if the user opts in.

#### Scenario: Reopening the tab
- **WHEN** the user chooses to remember sign-in and reopens the tab in the same browser profile
- **THEN** the tab retrieves the key list without prompting for the management key again

#### Scenario: Ending a session
- **WHEN** the user signs out or CPA rejects authorization with HTTP 401 or 403
- **THEN** the tab removes the saved key and prompts for manual sign-in

### Requirement: Client key management

The tab MUST use the CPA Management API to create, copy and delete keys. The regular list shows only masked keys and short fingerprints.

#### Scenario: Creating a key
- **WHEN** the administrator enters or generates a new key and optionally supplies a label
- **THEN** CPA adds the key without replacing other keys and rejects duplicates

#### Scenario: Copying or deleting in a filtered list
- **WHEN** the administrator clicks Copy or confirms deletion
- **THEN** the tab checks the full SHA-256 digest against the current CPA list and acts only on a unique match

#### Scenario: Editing a label
- **WHEN** the administrator clicks the pencil before the label
- **THEN** an editor opens, Enter saves the change and Escape cancels it

### Requirement: Interface languages

The interface MUST support Simplified Chinese (`zh-CN`), Traditional Chinese (`zh-TW`), English (`en`), Russian (`ru`), Vietnamese (`vi`), Korean (`ko`) and Turkish (`tr`).

#### Scenario: Automatic language selection
- **WHEN** the administrator uses automatic language selection
- **THEN** the interface follows the CPA language when available and otherwise uses the browser language
- **AND** English is the fallback when no supported language matches

#### Scenario: Manual selection
- **WHEN** the administrator selects a supported language
- **THEN** the interface displays its controls and messages in that language

### Requirement: CPA panel theme

The embedded tab MUST use the current CPA panel theme and colors whenever it can access the parent document.

#### Scenario: Theme change
- **WHEN** the panel switches between light, white and dark themes manually or automatically
- **THEN** the tab updates its palette without reloading and preserves open dialogs and entered data

#### Scenario: Standalone mode
- **WHEN** the user opens the tab separately or the browser restricts access to the parent document
- **THEN** Api Key Manager follows the system color scheme and responds to changes

### Requirement: Optional Keeper label synchronization

Api Key Manager MUST keep authorization and key management available independently of Keeper.

#### Scenario: Integration disabled
- **WHEN** the plugin starts with synchronization disabled or with neither Keeper settings nor `CPA_API_KEY_MANAGER_KEEPER_URL`
- **THEN** there is no statistics subscription, no background traffic to Keeper and no synchronization indicator in the key list

#### Scenario: Panel configuration
- **WHEN** the administrator opens the separate Keeper settings screen
- **THEN** the administrator can switch the integration on or off, change the address and replace or remove the password without installer prompts
- **AND** the server saves settings and the interface indicates when connecting requires a CPA restart

#### Scenario: Password protection
- **WHEN** the administrator opens saved settings or changes the Keeper address
- **THEN** the API never returns the password and the plugin never forwards the previous password to a new address

#### Scenario: Keeper failure
- **WHEN** Keeper times out or rejects sign-in
- **THEN** the plugin indicates a synchronization error and continues checking access and saving local changes without waiting for Keeper

#### Scenario: Matching and updating
- **WHEN** the execution identifier uniquely matches a key to an Api Key Manager entry in Keeper
- **THEN** the plugin writes, updates or clears its own label in the background and allows manual rechecking

#### Scenario: Protecting existing labels
- **WHEN** the match is ambiguous or Keeper contains a different manually assigned label
- **THEN** the plugin leaves the Keeper entry unchanged

### Requirement: Help on hover and keyboard focus

For controls with contextual help, the plugin SHALL show a localized tooltip after one second of uninterrupted hover or keyboard focus. Touch pointer events MUST NOT start the timer.

#### Scenario: Moving within a control
- **WHEN** the pointer moves over an icon inside the same button
- **THEN** the tooltip appears one second after the pointer first entered the button

#### Scenario: Moving to another control
- **WHEN** the administrator moves to another control before the delay expires
- **THEN** the first tooltip stays hidden and the second control starts its own one-second timer

#### Scenario: Keyboard focus
- **WHEN** the administrator focuses the refresh button with the keyboard for one second
- **THEN** the tooltip shows the localized refresh action

#### Scenario: Dismissing help
- **WHEN** the pointer leaves the control, the browser cancels the pointer interaction or the administrator presses Escape
- **THEN** the pending timer is cancelled and any visible tooltip closes
