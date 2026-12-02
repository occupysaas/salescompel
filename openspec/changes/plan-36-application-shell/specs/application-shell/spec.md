# Spec: application-shell

## Purpose

Give SalesCompel one signed-in, metadata-driven web application. Its pages
follow page layouts stored per object and assigned per profile, and they show
only what the user's token can reach through the public API.

## ADDED Requirements

### Requirement: Browser session
<!-- id: app-01 -->
The server SHALL provide a built-in public OAuth client `SalesCompelWeb`. Its
only redirect URI SHALL be `<public URL>/candidate/session/callback`, its
scopes `api refresh_token`. `GET /candidate/session/start` SHALL begin an
authorization-code login with S256 PKCE and `state`. The callback SHALL
exchange the code on the server and store the refresh token only in an
HttpOnly, SameSite=Strict cookie scoped to `/candidate/session`.
`POST /candidate/session/token` SHALL return a fresh access token and the
user's ID, name, username, language, locale and time zone.
`POST /candidate/session/logout` SHALL revoke the refresh token and clear the
cookie. Both POSTs SHALL require `X-SalesCompel-Session: 1` and an `Origin`
equal to the public URL.

#### Scenario: foreign return route
- **WHEN** `start` receives a `return` that is not an app hash route
- **THEN** the login returns to `#/`

#### Scenario: deactivated user
- **WHEN** a signed-in user is deactivated
- **THEN** the next `token` call returns 401 and clears the cookie

### Requirement: Tokens stay out of reach
<!-- id: app-02 -->
The web app SHALL hold the access token only in memory. No access or refresh
token SHALL be written to localStorage, sessionStorage, Pinia, a URL or a
JavaScript-readable cookie.

### Requirement: Live navigation
<!-- id: app-03 -->
A navigation destination mapped to an object SHALL be live when that object is
in the user's `GET sobjects` result and queryable, and planned otherwise.
Planned destinations SHALL be visible, disabled and not links. Queryable custom
objects SHALL appear in an "Objects" group.

### Requirement: Object list
<!-- id: app-04 -->
An object list SHALL show the records the user's SOQL returns, 50 at a time,
with the name field and up to four readable fields from the user's layout.
Columns SHALL sort on activation, with `aria-sort`, and "New" SHALL appear only
when the object is createable.

### Requirement: Record page
<!-- id: app-05 -->
A record page SHALL render the layout's detail sections in order, showing only
fields the user can read. Edit and Delete SHALL appear only when allowed. A
hidden record and an unknown ID SHALL produce the same not-found page.

### Requirement: Related lists
<!-- id: app-06 -->
A record page SHALL render the layout's related lists whose child object and
columns the user can read. Each shows up to its row limit, with "View all" and
"New" (prefilling the parent lookup).

### Requirement: Create and edit
<!-- id: app-07 -->
Forms SHALL follow the layout's edit sections (detail sections when none). A
field SHALL be editable only when describe marks it createable (new) or
updateable (edit). Edits SHALL send only changed fields. Server field errors
SHALL be shown on their fields.

### Requirement: Layout storage
<!-- id: app-08 -->
Layouts SHALL be stored per tenant and object with a unique name and a
validated version-1 body. They SHALL be assigned at most once per profile and
object. A layout SHALL NOT be deletable while assigned. Every tenant SHALL
start with "Account Layout" and "Contact Layout".

### Requirement: Layout resolution
<!-- id: app-09 -->
A user's layout for an object SHALL be the one assigned to their profile,
else the object's "<Label> Layout", else a generated layout with all fields in
one two-column section and one related list per child relationship.

### Requirement: describe/layouts
<!-- id: app-10 -->
`GET sobjects/{object}/describe/layouts` SHALL return the caller's layout in
Salesforce's documented shape (the subset listed in the OpenAPI file), with
unreadable fields and related lists removed and `editableFor*` following
field-level security. Only the master record type SHALL be served.

#### Scenario: field removed after layout saved
- **WHEN** a stored layout names a field that no longer exists or that the caller can't read
- **THEN** the response omits it and contains no empty layout item

### Requirement: Layout CLI
<!-- id: app-11 -->
`salescompel layout list|show|set|assign|delete` SHALL manage layouts. `show`
output fed to `set` SHALL round-trip unchanged. Each write SHALL bump the setup
revision.

### Requirement: Right-to-left and keyboard access
<!-- id: app-12 -->
`<html dir>` SHALL follow the language's direction, with mirrored layout. Every
action SHALL be reachable from the keyboard. Focus SHALL move to the page
heading on navigation. Pages SHALL have no serious or critical axe violations
in light and dark, left-to-right and right-to-left.
