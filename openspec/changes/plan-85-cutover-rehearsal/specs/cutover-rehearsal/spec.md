# Spec: cutover-rehearsal

## ADDED Requirements

### Requirement: Rehearse a cutover in a staging tenant

`cutover rehearse` SHALL create a new tenant marked as a rehearsal, run the cutover's steps into it and write `rehearsal.json` and `rehearsal.md`, also when a step fails. It SHALL refuse a tenant that exists.

#### Scenario: a clean run

- **WHEN** every step finishes without losses or differences
- **THEN** the exit code is 0 and the report gives the time of each step and the projected freeze window.

#### Scenario: a step fails

- **WHEN** the delta extract fails
- **THEN** the later steps are reported as not run and the projection as incomplete.

### Requirement: Reach nobody

A rehearsal tenant SHALL send no email and run no scheduled flow work.

#### Scenario: email access is opened

- **WHEN** an administrator of the rehearsal tenant sets email access to all
- **THEN** its email is still refused.

### Requirement: Delete only rehearsals

`cutover cleanup` SHALL delete a rehearsal tenant with everything it holds, and SHALL refuse every other tenant.

#### Scenario: an ordinary tenant

- **WHEN** cleanup names a tenant that no rehearsal made
- **THEN** it fails and nothing changes.
