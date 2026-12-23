# Plan 124: OpenID Connect sign-in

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

## Gaps

- **G124-01:** Two users of one organization can't have Federation IDs that
  differ only in case. Salesforce allows it. Email addresses are matched
  without regard to case, so allowing it could sign in the wrong person.
- **G124-02:** Describe reports the field as `groupable`, as it does every
  text field. Salesforce doesn't group by one this long.
