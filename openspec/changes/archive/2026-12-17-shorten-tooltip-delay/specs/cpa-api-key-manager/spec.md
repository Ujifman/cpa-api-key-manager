# Spec Delta

## ADDED Requirements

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
