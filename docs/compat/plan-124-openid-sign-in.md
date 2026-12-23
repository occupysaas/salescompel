# Plan 124: OpenID Connect sign-in

Guide: [Sign in with zeroauthy or another provider](../sign-in-providers.md).
Design: [Plan 124 design](../superpowers/specs/2026-12-23-plan-124-openid-sign-in-design.md).

## Observed on the trial org

2026-12-23, REST API v65.0, `User.FederationIdentifier`. Changed users were
restored afterwards.

| Request | Answer |
| --- | --- |
| Describe | `string`, label "SAML Federation ID", length 512, `nillable`, `createable`, `updateable`, `filterable`, `sortable`, not `groupable`, `idLookup`, `unique` false, `caseSensitive` false, not `permissionable` |
| A value another user has | 400 `FIELD_INTEGRITY_EXCEPTION`, "This Federation ID is already in use. Use a different Federation ID.: SAML Federation ID", field `FederationIdentifier` |
| The same value in another case | 204, stored as sent |
| A SOQL filter in another case | finds the user |
| 513 characters | 400, "SAML Federation ID: data value too large: …" |
| An empty string | 204, reads back as null |
| Spaces around the value | 204, stored without them |

## Decisions

| ID | Decision | Why |
| --- | --- | --- |
| D124-01 | A provider belongs to one organization and can sign in only its users. | One organization's provider must not reach another's data. |
| D124-02 | Users are never created at sign-in. The Federation ID must be on an active user. | An account at the provider isn't permission to enter. |
| D124-03 | Match by `sub` (exact), or by an email address the provider has verified (any case of A to Z only). | An unverified address proves nothing, and `İ` is not `i` in a domain. |
| D124-04 | Client secrets come only from `serve`'s environment. Everything else is read from the database for each sign-in. | No secret in backups; `disable` counts at once. |
| D124-05 | A missing secret or a provider that is down never stops the server or password sign-in. | One organization's mistake must not lock out the others. |
| D124-06 | ID tokens count only when signed with RS256, PS256 or ES256 by a published key, for this client, with this sign-in's nonce. State, PKCE and a cookie of the browser that asked are checked too. | Forged, stolen and replayed answers. |
| D124-07 | A failed sign-in shows one text for every cause. The log has the cause and the provider's name only. | The page must not tell who has an account. |
| D124-08 | The way back to the web app is a page that goes on by itself, not a redirect. | Browsers don't send its `Strict` session cookie on redirects that another site began. |
| D124-09 | A 401 to the secret in the header is tried once more with the secret in the form. | zeroauthy and Auth0 announce both, and by default take only the form. |

## Tests

- `internal/oidc`: each token check against a made-up provider, keys that
  change, unsafe addresses, both ways to send the secret.
- `internal/platform/oidc_signin_test.go`: the flow, with replays, other
  browsers, other organizations, inactive users, and the server's own
  restricted database logins.
- `web/test/sign-in-provider.spec.ts`: a browser and a real zeroauthy, on
  different sites, in the `browser` acceptance group.

## Gaps

- **G124-01:** Two users of one organization can't have Federation IDs that
  differ only in case. Salesforce allows it. Email addresses are matched
  without regard to case, so allowing it could sign in the wrong person.
- **G124-02:** Describe reports the field as `groupable`, as it does every
  text field. Salesforce doesn't group by one this long.
- **G124-03:** No SAML, and no Setup page for providers; an operator uses the
  command. Imported `AuthProvider` metadata is stored but not used.
- **G124-04:** Signing out doesn't sign out of the provider, and the provider
  can't end a SalesCompel session (no back-channel logout).
- **G124-05:** An organization can't turn password sign-in off.
- **G124-06:** Two tabs of the web app that sign in at the same time can both
  fail, because the app keeps one pending sign-in per browser (Plan 36).
  Nobody gets the wrong session; signing in again works.
- **G124-07:** While a provider is down, each press on its button asks it
  again, for up to ten seconds. The sign-in throttle limits how often.
