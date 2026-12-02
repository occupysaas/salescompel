# Design: plan-36-application-shell

The full design is `docs/superpowers/specs/2026-12-01-plan-36-application-shell-design.md`.
This file records the decisions it rests on.

## Maintainer decisions (2026-12-01)

- Plan 36 owns page layout storage. Plan 35 deploys and retrieves `Layout`
  into it.
- Layouts change through the CLI (and Plan 35 deploys later). No browser
  layout editor.
- Layouts are assigned per profile. Record-type assignment waits for record
  types.
- The refresh token lives in an HttpOnly cookie. The access token stays in
  memory.
- Approach: the fixture preview becomes the live app, and the token-paste
  page is retired.
- Single sign-on with an OpenID Connect provider is a separate follow-up plan.

## Builder calls recorded in the spec

- Session endpoints are candidate extensions under `/candidate/session/`.
- Navigation items go live when their object exists for the user. Custom
  objects go in an "Objects" group.
- Until Plan 42, list columns are the name field plus the first four
  readable layout fields.
- Layout resolution: profile assignment, then "<Label> Layout", then a
  generated layout.
- The language switcher is per browser and doesn't write to the User record.
- `@axe-core/playwright` is added as a dev dependency.
