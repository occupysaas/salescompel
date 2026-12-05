# Plan 37 — Leads and conversion: observations and decisions

Plan 37 implements the candidate Lead object, conversion service and Leads web
flow. Full CI acceptance is pending.

[Approved design](../superpowers/specs/2026-12-04-plan-37-leads-conversion-design.md) · [OpenSpec contract](../../openspec/changes/plan-37-leads-conversion/specs/leads/spec.md) · [Clean-room policy](../../CLEAN_ROOM.md)

## Reference review (2026-12-04)

The controller supplied private captures from an authorized Base Edition trial org. Using an admin alias, the controller exercised public v65.0 interfaces through Salesforce CLI REST describe and SOQL, and SOAP convertLead through the CLI's bundled JSforce. The controller deleted the probe records. No identifiers, user names or instance names are published.

Throughout the tables, **observed** means the controller captured the value, **documented** requires a specific public documentation source (no row uses this status), and **assumed** identifies candidate policy or unverified reference behavior. No restricted-user session was available. Profile queries establish grants only.

## Changelog review

Pending. No release-note review was performed in this capture.

## Decisions

For the following differences, **observation overrides the approved spec**:

- Seed the five D37-01 statuses in capture order. A converted status on create is accepted. On create or update, setting Status alone never converts a lead. The reference also accepted an unknown status on create. The candidate rejects an unknown status only when the picklist is restricted.
- Omit MobilePhone from Lead and its mapping (G37-10).
- Use the D37-05 codes, including the cross-reference permission error. Remove identifying details from the repeated-conversion message.
- Permit deletion of converted leads through normal delete access. The admin delete succeeded. Applying the same rule to other callers is assumed.
- Copy Description to Contact only. Apply D37-06 to each target and D37-07 to the new opportunity.

The candidate reserves all five conversion fields for the conversion service, keeps an existing account unchanged and stores Lead sharing at Edit (G37-08, G37-09 and G37-06).

### D37-01 LeadStatus table

Observed in the LeadStatus query and Lead.Status describe.

| ApiName | MasterLabel | SortOrder | IsDefault | IsConverted | active |
| --- | --- | --- | --- | --- | --- |
| New | New | 1 | true | false | true |
| Contacted | Contacted | 2 | false | false | true |
| Nurturing | Nurturing | 3 | false | false | true |
| Qualified | Qualified | 4 | false | true | true |
| Unqualified | Unqualified | 5 | false | false | true |

### D37-02 Lead fields

Observed in Lead describe (createable, searchable, prefix `00Q`). Required means the caller must supply the field on create. Name is computed. Status, OwnerId and IsConverted have server defaults. Flags below describe the reference, including the import exception in G37-08.

| API name | label | type | length/precision | required | createable | updateable |
| --- | --- | --- | --- | --- | --- | --- |
| Salutation | Salutation | picklist | 40 | no | yes | yes |
| FirstName | First Name | string | 40 | no | yes | yes |
| LastName | Last Name | string | 80 | yes | yes | yes |
| Name | Full Name | string | 121 | no | no | no |
| Title | Title | string | 128 | no | yes | yes |
| Company | Company | string | 255 | yes | yes | yes |
| Email | Email | email | 80 | no | yes | yes |
| Phone | Phone | phone | 40 | no | yes | yes |
| MobilePhone | absent | — | — | — | — | — |
| Website | Website | url | 255 | no | yes | yes |
| Status | Status | picklist | 255 | no | yes | yes |
| LeadSource | Lead Source | picklist | 255 | no | yes | yes |
| Industry | Industry | picklist | 255 | no | yes | yes |
| Rating | Rating | picklist | 255 | no | yes | yes |
| AnnualRevenue | Annual Revenue | currency | precision 18 scale 0 | no | yes | yes |
| NumberOfEmployees | Employees | int | — | no | yes | yes |
| Street | Street | textarea | 255 | no | yes | yes |
| City | City | string | 40 | no | yes | yes |
| State | State/Province | string | 80 | no | yes | yes |
| PostalCode | Zip/Postal Code | string | 20 | no | yes | yes |
| Country | Country | string | 80 | no | yes | yes |
| Description | Description | textarea | 32000 | no | yes | yes |
| OwnerId | Owner ID | reference | 18 | no | yes | yes |
| IsConverted | Converted | boolean | — | no | yes | no |
| ConvertedDate | Converted Date | date | — | no | no | no |
| ConvertedAccountId | Converted Account ID | reference | 18 | no | no | no |
| ConvertedContactId | Converted Contact ID | reference | 18 | no | no | no |
| ConvertedOpportunityId | Converted Opportunity ID | reference | 18 | no | no | no |

OwnerId references Group or User in the reference. The candidate supports user owners. The three converted references target Account, Contact and Opportunity respectively. Creating with IsConverted=true and no converted IDs returned FIELD_INTEGRITY_EXCEPTION, “Converted Account empty for a Converted Lead.: Converted Account ID”.

### D37-03 Picklists

Observed in Lead describe, in display order. All entries are active and none is default. Status uses D37-01 with New as default.

| Field | Values |
| --- | --- |
| Salutation | Mr., Ms., Mrs., Dr., Prof., Mx. |
| LeadSource | Advertisement, Employee Referral, External Referral, Partner, Public Relations, Seminar - Internal, Seminar - Partner, Trade Show, Web, Word of mouth, Other |
| Industry | Agriculture, Apparel, Banking, Biotechnology, Chemicals, Communications, Construction, Consulting, Education, Electronics, Energy, Engineering, Entertainment, Environmental, Finance, Food & Beverage, Government, Healthcare, Hospitality, Insurance, Machinery, Manufacturing, Media, Not For Profit, Other, Recreation, Retail, Shipping, Technology, Telecommunications, Transportation, Utilities |
| Rating | Hot, Warm, Cold |

### D37-04 Defaults

The reference org default for Organization.DefaultLeadAccess was ReadEditTransfer (observed, SOQL). The candidate represents it as Edit. Profile-owned PermissionSet queries supplied the observed rows.

| Profile | Lead Read / Create / Edit / Delete | View All / Modify All | PermissionsConvertLeads | Status |
| --- | --- | --- | --- | --- |
| System Administrator | yes / yes / yes / yes | yes / yes | true | observed |
| Standard User | yes / yes / yes / yes | no / no | true | observed |
| Read Only | yes / no / no / no | no / no | false | assumed, profile absent in this edition |
| Minimum Access - Salesforce | no / no / no / no | no / no | false | observed |

### D37-05 Error codes and messages

Observed rows come from admin REST writes or SOAP conversion. Assumed rows follow controller permission rulings.

| Operation | Code | Message or result | Status |
| --- | --- | --- | --- |
| PATCH converted lead | CANNOT_UPDATE_CONVERTED_LEAD | cannot reference converted lead | observed |
| DELETE converted lead | Success | Admin delete succeeded. Normal delete access governs the candidate. | observed as admin only |
| Convert again | CANNOT_UPDATE_CONVERTED_LEAD | Reference: `This lead was already converted to the contact <Contact Name> on <date>.` Candidate: “This lead was already converted.” | observed, candidate message redacted |
| Non-converted convertedStatus | INVALID_STATUS | invalid convertedStatus: New (field Status, substitute the supplied value) | observed |
| Missing convertedStatus | REQUIRED_FIELD_MISSING | convertedStatus is required. (field Status) | observed |
| Missing Convert Leads | INSUFFICIENT_ACCESS | You don't have permission to convert leads. | assumed |
| contactId without accountId | REQUIRED_FIELD_MISSING | accountId must be specified if contactId is not null (field Id) | observed |
| Contact on another account | INVALID_ID_FIELD | We can't convert the lead because the contact isn't associated with the account. | observed |
| Nonexistent or hidden accountId | INSUFFICIENT_ACCESS_ON_CROSS_REFERENCE_ENTITY | You do not have the required permissions. To continue, you must have the 'Read' permission on the selected account record. | observed for nonexistent ID, assumed for hidden |
| Nonexistent or hidden contactId | INSUFFICIENT_ACCESS_ON_CROSS_REFERENCE_ENTITY | You do not have the required permissions. To continue, you must have the 'Read' permission on the selected contact record. | assumed |
| Visible contact without Edit | INSUFFICIENT_ACCESS_ON_CROSS_REFERENCE_ENTITY | You do not have the required permissions. To continue, you must have the 'Edit' permission on the selected contact record. | assumed |

### D37-06 Field mapping

Conversion probes compared the resulting records through public interfaces. Address parts in both mappings are Street, City, State, PostalCode and Country.

| Target | Mapping and reuse | Status |
| --- | --- | --- |
| New Account | Company → Name, address parts → corresponding Billing fields, Phone, Website, Industry, AnnualRevenue, NumberOfEmployees. LeadSource → AccountSource. Description stayed empty. | observed; Rating unavailable on reference Account |
| New Contact | Salutation, FirstName, LastName, Title, Email, Phone, Description, LeadSource, address parts → corresponding Mailing fields. AccountId points to the conversion account. | observed |
| New Opportunity | AccountId and ContactId point to conversion targets. LeadSource was copied. Description stayed empty. | observed |
| Existing Account | Blank Phone filled from Lead, Name retained. Candidate only reads this account. | observed (G37-09) |
| Existing Contact | overwriteLeadSource=true replaced LeadSource with the lead’s value. Other fields in the probe stayed unchanged. Candidate accepts overwriteLeadSource but currently changes no fields (G37-12). | observed |

The candidate catalog omits AccountSource, Opportunity.ContactId and Contact.LeadSource. Conversion skips these fields and records the opportunity’s contact through its primary contact role (G37-11, G37-12).

### D37-07 Opportunity defaults on conversion

| Field or option | Result | Status and source |
| --- | --- | --- |
| Name | Company by default, opportunityName verbatim when provided | observed, SOAP conversion |
| StageName | Qualify in this tenant (probability 10, forecast category Pipeline). Candidate selects the first active open stage by SortOrder. | observed value, controller selection rule |
| CloseDate | Conversion on 2026-12-04 yielded 2026-12-31 in a calendar fiscal year. Candidate uses the last day of the current UTC calendar quarter. | observed date, assumed for other fiscal calendars |
| OpportunityContactRole | Role null, IsPrimary true for the conversion contact | observed, conversion readback |
| Owner | Caller by default | observed, conversion readback |
| doNotCreateOpportunity | opportunityId null | observed, SOAP conversion |
| Lead after conversion | Qualified, IsConverted true, ConvertedDate current UTC date | observed, conversion readback |

### D37-08 Field security on conversion

| Condition | Candidate behavior | Status and source |
| --- | --- | --- |
| Caller cannot read a source field or edit a mapped destination field | Treat unreadable source values as empty and omit unwritable target fields. Normal create validation still applies. A failing create rolls back the transaction. | assumed, approved design; restricted-user conversion unobserved |

## Implementation record

The paths and test names below describe the implementation at HEAD. These
are candidate proofs, not additional Salesforce observations. Tasks 2–7 added
the focused tests and CI journeys; full CI acceptance is pending. The API
and browser journeys below are registered for CI, with runtime results
awaiting that run.

### Catalog, storage and permissions

- [seed_lead.go](../../internal/metadata/seed_lead.go) and
  [seed_lead_statuses.go](../../internal/metadata/seed_lead_statuses.go) define
  Lead and the five ordered LeadStatus rows. Lead is queryable, searchable
  and writable; LeadStatus is read-only. Evidence:
  [seed_lead_test.go](../../internal/metadata/seed_lead_test.go),
  `TestLeadSeed` and `TestLeadStatuses`;
  [lead_catalog_test.go](../../internal/platform/lead_catalog_test.go),
  `TestLeadCatalogQueries` and `TestLeadCatalogWrites`.
- [0015_leads.sql](../../internal/migration/migrations/0015_leads.sql)
  upgrades existing tenants, including catalog, storage, grants, layout and
  list view. New-tenant layout and list-view seeds live in
  [layout/seed.go](../../internal/layout/seed.go) and
  [listviewseed/builtin.go](../../internal/listviewseed/builtin.go).
  Evidence: [leads_test.go](../../internal/migration/leads_test.go),
  `TestLeadsUpgrade`. Migration numbering is rechecked at merge.
- [permissions.go](../../internal/policy/permissions.go) and
  [load.go](../../internal/policy/load.go) carry ConvertLeads;
  [seed_setup.go](../../internal/metadata/seed_setup.go) seeds its setup
  exposure and [seed_sharing.go](../../internal/metadata/seed_sharing.go)
  sets Lead OWD to Edit. System Administrator and Standard User get Convert
  Leads; Read Only and Minimum Access do not. Evidence:
  [lead_catalog_test.go](../../internal/platform/lead_catalog_test.go),
  `TestLeadProfileDefaults`;
  [lead_convert_access_test.go](../../internal/platform/lead_convert_access_test.go),
  `TestConvertLeadSharingPrerequisite` and `TestConvertAccess`.

### Writes and conversion

- [lead.go](../../internal/records/lead.go) locks the Lead row for updates
  and conversion. Ordinary Status assignment does not convert a lead;
  client writes cannot set conversion fields. Converted-lead updates fail,
  while normal delete access still applies. Evidence:
  [lead_write_test.go](../../internal/platform/lead_write_test.go),
  `TestLeadWrites`; [lead_test.go](../../internal/records/lead_test.go),
  `TestMarkConverted`.
- [lead_convert.go](../../internal/records/lead_convert.go) and
  [lead_mapping.go](../../internal/records/lead_mapping.go) perform conversion
  in the caller's transaction: validate active converted status, require
  Convert Leads and Lead edit access, check reused references, create or
  reuse targets, create the primary contact role and mark the Lead converted.
  Mapping respects source read and destination field access. New records
  use the requested active user owner or caller, and opportunities use the
  first active open stage by SortOrder and UTC calendar-quarter end.
  Evidence: [lead_convert_test.go](../../internal/platform/lead_convert_test.go),
  `TestConvertNewRecords`, `TestConvertExistingAccountAndContact`,
  `TestConvertDoNotCreateOpportunity` and `TestConvertTwice`;
  [lead_convert_access_test.go](../../internal/platform/lead_convert_access_test.go),
  `TestConvertValidation`, `TestConvertAccess`, `TestConvertFieldSecurity`
  and `TestConvertExistingAccountReadOnly`;
  [lead_source_test.go](../../internal/records/lead_source_test.go),
  `TestConvertUnreadableLeadSourceKeepsContact` (injects a test-only catalog field).
- [lead_convert_atomic_test.go](../../internal/platform/lead_convert_atomic_test.go)
  covers late-failure rollback (`TestConvertRollsBack`), concurrent conversion
  (`TestConvertConcurrent`), owner/stage selection
  (`TestConvertOwnerAndTenantStage`) and search synchronization
  (`TestConvertSearchIndex`). R17: the rollback test creates an optional
  custom Opportunity field, then injects required-field metadata only in
  its isolated test tenant. Schema administration forbids required custom
  fields on standard objects; this seam does not add that production feature.
- R15: converted-into records may be deleted under normal access. Their
  foreign keys use `ON DELETE SET NULL` in the migration and new-tenant
  schema, leaving the Lead converted and its corresponding links null.
  The reference capture proves deletion succeeds, but does not establish
  whether it retains dangling IDs. Evidence:
  [lead_convert_atomic_test.go](../../internal/platform/lead_convert_atomic_test.go),
  `TestConvertDeleteTargets`;
  [leads_delete_test.go](../../internal/migration/leads_delete_test.go),
  `TestLeadsDeleteConvertedTargets`.

### API, web and CI coverage

- [http_leads.go](../../internal/platform/http_leads.go) serves
  `POST /services/data/v65.0/candidate/leads/{id}/convert` with strict
  camelCase JSON, the four target/result IDs (opportunityId may be null),
  and the normal error envelope. It also serves
  `GET /services/data/v65.0/candidate/leads/permissions` for caller capability
  discovery. [candidate-openapi.yaml](../../api/candidate-openapi.yaml)
  declares these candidate routes and the Lead/LeadStatus sObject surfaces.
  Evidence: [http_leads_test.go](../../internal/platform/http_leads_test.go),
  `TestHTTPLeadConvert` and `TestHTTPLeadPermissions`.
- [navigation.ts](../../web/src/app/navigation.ts) activates Sales → Leads
  at `/o/Lead` from the caller's queryable catalog.
  [SalesPath.vue](../../web/src/records/SalesPath.vue),
  [path-state.ts](../../web/src/records/path-state.ts) and
  [record-state.ts](../../web/src/records/record-state.ts) provide the
  non-converted status path and permission-aware Convert action.
  [LeadConvertForm.vue](../../web/src/records/LeadConvertForm.vue) and
  [lead-convert-state.ts](../../web/src/records/lead-convert-state.ts)
  provide new/reused targets, active converted-status selection, owner and
  optional opportunity controls, server errors and linked results via
  [ConvertedLeadBanner.vue](../../web/src/records/ConvertedLeadBanner.vue).
  Labels are localized in the five `locales/messages` catalogs. Evidence:
  [navigation.test.ts](../../web/test/navigation.test.ts),
  `live destinations follow the queryable catalog without changing the inventory`;
  [lead-path.test.ts](../../web/test/lead-path.test.ts),
  `Lead steps exclude inactive and converted statuses, sort and use API labels`;
  [lead-record-state.test.ts](../../web/test/lead-record-state.test.ts),
  `Lead path loads API statuses once, updates Status and becomes read-only after conversion`;
  [lead-convert-state.test.ts](../../web/test/lead-convert-state.test.ts),
  `conversion defaults use Company, current user and first converted status by SortOrder`
  and `inactive converted statuses are excluded using the Lead Status describe picklist`;
  [lead-render.test.ts](../../web/test/lead-render.test.ts),
  `Lead actions, converted links, keyboard path and conversion form labels render accessibly`.
- [candidate-leads.ts](../../compat/clients/node/src/candidate-leads.ts)
  registers admin and Standard User conversion with SOQL target/role/Lead
  readback, Read Only denial and converted-update refusal. Converted status
  lookup orders by SortOrder. Registration lives in
  [candidate-oauth-worker.ts](../../compat/clients/node/src/candidate-oauth-worker.ts)
  and [candidate-acceptance-contract.ts](../../compat/clients/node/src/candidate-acceptance-contract.ts).
  Offline helper evidence: [candidate-leads.test.ts](../../compat/clients/node/test/candidate-leads.test.ts),
  `SOQL read-back requires exactly one row and exact field values` and
  `cleanup attempts every fixture in dependency order and labels failures`.
  [leads.spec.ts](../../web/test/leads.spec.ts), `lead conversion journey`,
  covers browser conversion, the opportunity link and its primary contact
  role. This browser suite and full candidate acceptance run in CI only;
  they were not run locally for this documentation task.

## Gaps

| Gap | Candidate boundary |
| --- | --- |
| G37-01 SOAP convertLead and Apex | Single-record candidate REST route only. |
| G37-02 Bulk conversion | One lead per request. |
| G37-03 Custom field mapping | Fixed standard mappings only. A target absent from the catalog is skipped. |
| G37-04 Duplicate matching | Explicit existing IDs or new records; no match list. |
| G37-05 Queues as owners | Active user owners only. |
| G37-06 Transfer access level | ReadEditTransfer stored as Edit. |
| G37-07 Fiscal-quarter close date | Uses UTC calendar quarters. Custom fiscal years remain unsupported. |
| G37-08 Importing converted leads | Reference IsConverted is createable. Candidate reports false and rejects client writes. |
| G37-09 Filling blank fields of an existing account on conversion | Candidate preserves all existing account fields, including blanks. |
| G37-10 MobilePhone | Absent from the reference Lead. Candidate omits it from seeds and mapping. |
| G37-11 AccountSource and Opportunity.ContactId not in the catalog | Conversion skips these two reference mappings. |
| G37-12 Contact.LeadSource not in the catalog | Conversion omits this mapping; overwriteLeadSource is accepted but has no effect (R16). |
| G37-13 Lead sharing | Manual lead sharing through LeadShare is unavailable. Organization.DefaultLeadAccess is not exposed. |
| G37-14 LeadSource picklists | Lead and Opportunity have different LeadSource values. Conversion leaves Opportunity.LeadSource empty when the lead value is absent from its active picklist. |
