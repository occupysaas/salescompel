# Proposal: plan-36-application-shell

## Why

SalesCompel's web UI is split in two: a working page you reach by pasting a
token, and a navigation and visual preview that runs on fixtures. Plans 37–43
need a real application frame to put their screens in. The Plan 36 spec and
plan (`docs/superpowers/specs/2026-12-01-plan-36-application-shell-design.md`,
`docs/superpowers/plans/2026-12-01-plan-36-application-shell.md`) define it.
This change package locks it as requirements.

## What Changes

- Browser sign-in through the existing OAuth login, using a built-in
  `SalesCompelWeb` client and `/candidate/session/*` endpoints. The refresh
  token is kept in an HttpOnly cookie.
- A connected app frame with live navigation, object lists, record pages,
  related lists, and create and edit forms, all driven by describe and page
  layouts.
- Page layouts stored per object and assigned per profile, served at
  `describe/layouts`, and managed by `salescompel layout`.
- Right-to-left, keyboard access and automated accessibility checks.
- The token-paste page and the fixture preview are retired.

## Capabilities

### New Capabilities

- `application-shell`: the signed-in web application and page layouts.

### Modified Capabilities

- OAuth: a second built-in client and browser sessions.

## Impact

- New migration (number taken at merge), `sc_setup.layouts` and
  `sc_setup.layout_assignments`.
- `internal/layout` (new), `internal/platform`, `cmd/salescompel`,
  `api/candidate-openapi.yaml`, `web/`, the Node acceptance suite.
- Plan 35 deploys `Layout` metadata into this storage (boundary recorded on
  #25).
