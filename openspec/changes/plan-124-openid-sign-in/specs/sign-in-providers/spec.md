# Spec: sign-in-providers

## ADDED Requirements

### Requirement: Sign an existing user in

The system SHALL sign in the active user of the provider's organization whose Federation ID matches the checked ID token, and SHALL create no user.

#### Scenario: a linked user

- **WHEN** the provider confirms a person whose Federation ID an active user has
- **THEN** the application gets an authorization code for that user.

#### Scenario: nobody matches

- **WHEN** no active user of the provider's organization has that Federation ID
- **THEN** the sign-in fails, and the page doesn't say why.

### Requirement: Refuse answers that don't belong to the request

The system SHALL accept an answer once, within ten minutes, only from the browser that asked, and only with an ID token signed by the provider for this client and this request.

#### Scenario: a stolen answer

- **WHEN** another browser opens the callback address
- **THEN** the sign-in fails and the pending request stays usable for the right browser.

### Requirement: Keep password sign-in available

A provider that is down, disabled or without its secret SHALL stop neither the server nor password sign-in.

#### Scenario: the provider is down

- **WHEN** a person presses the button and the provider doesn't answer
- **THEN** the sign-in page comes back and the password works.
