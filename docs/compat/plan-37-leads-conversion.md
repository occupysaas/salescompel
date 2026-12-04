# Plan 37 — Leads and conversion: evidence and decisions

Status: 2026-12-03. Tasks 1 to 7 are implemented. The acceptance steps with
unmodified clients and the browser journeys passed in their
[first CI run](https://github.com/dneidig/salescompel/actions/runs/47215343860)
on commit `edd05f8`. They show how the candidate behaves, not how Salesforce does.
No Salesforce org was contacted for this plan, so no row is `observed`.

Plan: [Plan 37](../superpowers/plans/2026-12-03-plan-37-leads-conversion.md).
Policy: [CLEAN_ROOM.md](../../CLEAN_ROOM.md).

- `documented`: the linked public page states the fact.
- `assumed`: a candidate choice, an inference or an unofficial source. The row
  gives the reason, and a G37 gap says what would settle it.

## Changelog review

Reviewed the Winter '27 [Release Note Changes][changes] page for entries added
since Plan 38's review of 2026-12-02. The newest entries that mention leads are
from the week of November 30, 2026, and concern converting referrals into
leads. They don't change Lead or its conversion. This covers one page only,
not every release note (G37-11).

## Lead statuses

| Label and API name | SortOrder | IsDefault | IsConverted | Status | Source / reason |
| --- | --- | --- | --- | --- | --- |
| Open | 1 | true | false | label documented, flags assumed | [Default picklist values][defaults]; first value taken as the default |
| Contacted | 2 | false | false | label documented, flags assumed | [Default picklist values][defaults] |
| Qualified | 3 | false | true | label documented, flags assumed | [Default picklist values][defaults]; the only value that fits a converted lead |
| Unqualified | 4 | false | false | label documented, flags assumed | [Default picklist values][defaults] |

The page describes Salesforce Classic defaults. Plan 38 found that a trial org
used different opportunity stages from that page, so the list may differ there
too (G37-02). [LeadStatus][leadstatus] documents the fields ApiName,
IsConverted, IsDefault, MasterLabel and SortOrder, and that the object can be
queried and described but not written.

## Lead fields

Types and write flags come from [Lead][lead], lengths from [Lead Fields][fields].
A row is `documented` unless it says otherwise. System fields keep the shared
platform contract.

| API name | Label | Type | Length | Required | Createable | Updateable | Note |
| --- | --- | --- | --- | --- | --- | --- | --- |
| Salutation | Salutation | picklist | 255 | no | yes | yes | width is the candidate's picklist width |
| FirstName | First Name | string | 40 | no | yes | yes | |
| LastName | Last Name | string | 80 | yes | yes | yes | |
| Name | Full Name | string | 203 | — | no | no | compound; MiddleName and Suffix are not modelled |
| Company | Company | string | 255 | yes | yes | yes | describe shows it nillable, the text says required |
| Title | Title | string | 128 | no | yes | yes | |
| Email | Email | email | 80 | no | yes | yes | |
| Phone | Phone | phone | 40 | no | yes | yes | |
| MobilePhone | Mobile Phone | phone | 40 | no | yes | yes | |
| Fax | Fax | phone | 40 | no | yes | yes | |
| Website | Website | url | 255 | no | yes | yes | |
| Street | Street | textarea | 255 | no | yes | yes | |
| City | City | string | 40 | no | yes | yes | |
| State | State/Province | string | 80 | no | yes | yes | |
| PostalCode | Zip/Postal Code | string | 20 | no | yes | yes | |
| Country | Country | string | 80 | no | yes | yes | |
| Address | Address | address | — | — | no | no | compound |
| Status | Status | picklist | 255 | yes | yes | yes | defaulted on create |
| LeadSource | Lead Source | picklist | 255 | no | yes | yes | |
| Rating | Rating | picklist | 255 | no | yes | yes | |
| Industry | Industry | picklist | 255 | no | yes | yes | |
| AnnualRevenue | Annual Revenue | currency | 18,0 | no | yes | yes | precision assumed: same as Account |
| NumberOfEmployees | Employees | int | 8 digits | no | yes | yes | digits assumed: same as Account |
| Description | Description | textarea | 32000 | no | yes | yes | |
| OwnerId | Owner ID | reference(User) | 18 | defaulted | yes | yes | queues are out of scope |
| IsConverted | Converted | boolean | — | — | no | no | Salesforce lists Create; see G37-05 |
| ConvertedDate | Converted Date | date | — | no | no | no | as above |
| ConvertedAccountId | Converted Account ID | reference(Account) | 18 | no | no | no | as above |
| ConvertedContactId | Converted Contact ID | reference(Contact) | 18 | no | no | no | as above |
| ConvertedOpportunityId | Converted Opportunity ID | reference(Opportunity) | 18 | no | no | no | as above |

Labels other than Employees, Converted and Zip/Postal Code are `assumed` from
the matching Contact and Account fields.

### New fields on Account and Contact

Conversion fills them (see "Field mapping"). They are optional and writable, and
they follow the existing fields. The default Account and Contact layouts show
them. On upgrade a layout changes only if it still equals its old default.

| Field | Label | Type | Length | Status |
| --- | --- | --- | --- | --- |
| Account.Rating | Account Rating | picklist | 255 | label assumed |
| Account.AccountSource | Account Source | picklist | 255 | label assumed |
| Contact.LeadSource | Lead Source | picklist | 255 | label assumed |
| Contact.Fax | Business Fax | phone | 40 | label assumed |

## Picklists

| Field | Values | Status | Source / reason |
| --- | --- | --- | --- |
| Lead.LeadSource, Contact.LeadSource | the values of Opportunity.LeadSource | documented | [Default picklist values][defaults] lists the same values for all three |
| Account.AccountSource | the same values | assumed | not on that page; conversion copies LeadSource into it |
| Lead.Rating, Account.Rating | Hot; Warm; Cold | documented | [Default picklist values][defaults] |
| Lead.Industry | the candidate's Account.Industry list | assumed | the page's list has the same entries; reusing ours keeps copied values valid |
| Lead.Salutation | the candidate's Contact.Salutation list | assumed | the page lists five of its six values; reusing ours keeps copied values valid |

## Field mapping

Source: [Lead Conversion Field Mapping][mapping], `documented` unless noted.
Person Account targets are out of scope.

| Lead field | Account | Contact | Opportunity |
| --- | --- | --- | --- |
| Company | Name | — (through AccountId) | Name, when no name is given |
| FirstName, LastName | — | FirstName, LastName | — |
| Salutation | — | Salutation (`assumed`) | — |
| Title | — | Title | — |
| Email | — | Email | — |
| Phone | Phone | Phone | — |
| MobilePhone | — | MobilePhone | — |
| Fax | Fax | Fax | — |
| Website | Website | — | — |
| Street, City, State, PostalCode, Country | Billing address | Mailing address | — |
| LeadSource | AccountSource | LeadSource | LeadSource |
| Rating | Rating | — | — |
| Industry | Industry | — | — |
| AnnualRevenue | AnnualRevenue | — | — |
| NumberOfEmployees | NumberOfEmployees | — | — |
| Description | — | Description | — |
| OwnerId | OwnerId | OwnerId | OwnerId |

**Fit.** Every target is at least as long as its source, except
Opportunity.Name: 120 characters against Company's 255. A value that is too long
fails the conversion with `STRING_TOO_LONG` and is not cut. [convertLead()][convert]
documents that rule since API version 15.0.

**New records.** Mapped lead values win over the target's default values
(`documented`, [Considerations][notes]).

**Existing records.** Only empty fields are filled. For an address, each empty
part is filled on its own, so a partly filled address can be completed from the
lead (`documented`, [Considerations][notes]). Existing values, including names
and IDs, stay. The one exception is the contact's LeadSource when
`overwriteLeadSource` is set (`documented`, [convertLead()][convert]).

## Conversion defaults

| Question | Decision | Status | Source / reason |
| --- | --- | --- | --- |
| Opportunity name | the given name, at most 80 characters, else Company | documented | [convertLead()][convert] |
| Opportunity stage | the first active stage by SortOrder | documented | [Default values][stage]: the first Stage value |
| Opportunity close date | last day of the current fiscal quarter; the candidate has only calendar quarters | documented | [Mapping][mapping]; the candidate has no fiscal year setting |
| Time zone for "current" | the organization's time zone | assumed | not stated (G37-06) |
| Owner of new records | `ownerId`, else the lead's owner | documented | [convertLead()][convert] |
| Opportunity | created unless `doNotCreateOpportunity` is true | documented | [convertLead()][convert] |
| Contact role | one OpportunityContactRole for the contact, without a Role | assumed | [Considerations][notes] only implies that a role is created |
| Primary contact role | primary if the opportunity has no primary yet | assumed | keeps an existing opportunity's primary (G37-04) |
| ConvertedDate | the conversion date in the organization's time zone | assumed | [Lead][lead] says only "date" |
| Converted lead | read-only; stays queryable through the API | documented | [Lead][lead] |
| Deleting a converted lead | allowed through the API with normal Delete access | documented | [Convert Qualified Leads][howto] |
| `overwriteLeadSource` with an empty LeadSource on the lead | the contact keeps its value | assumed | the page speaks of overwriting with the lead's value, not of clearing |
| Undoing a conversion | not possible | documented | [Convert Qualified Leads][howto] |

## Permissions and sharing

| Question | Decision | Status | Source / reason |
| --- | --- | --- | --- |
| Needed to convert | Convert Leads, Edit on Lead, Create and Edit on Account and Contact, and on Opportunity unless it is declined | documented | [convertLead()][convert] |
| Conflict between sources | [Convert Qualified Leads][howto] also asks for Create on leads, and for only Create or only Edit on Opportunity. The candidate follows the API page | assumed | the route is an API (G37-07) |
| Who has Convert Leads | System Administrator and Standard User | assumed | no source for the seeded profiles |
| Lead default for new orgs | Public Read/Write/Transfer, API value `ReadEditTransfer` | documented | [Default access levels][owd-defaults], [Organization][organization] |
| What it allows | everyone with object access reads, edits and transfers; only the owner and those above delete or share | documented | [Access settings][owd] |
| Consequence | a user who may transfer can take a lead over and then delete it as its owner | assumed | follows from the two rules above |
| Other values | None, Read, Edit | documented, Read assumed | [Organization][organization] lists None, Edit and ReadEditTransfer; [Access settings][owd] offers Public Read Only for most objects |
| LeadShare | LeadId, UserOrGroupId, LeadAccessLevel (Read, Edit, All), RowCause | documented | [LeadShare][leadshare] |

## Errors

The codes follow the [status code list][errors] where it fits. Messages, and the
choice of code where the list is silent, are `assumed` (G37-03).

| Situation | HTTP | Code | Status |
| --- | --- | --- | --- |
| Update a converted lead | 400 | `CANNOT_UPDATE_CONVERTED_LEAD` | code documented |
| Convert a converted lead | 400 | `CANNOT_UPDATE_CONVERTED_LEAD` | assumed; public forum posts report this code from conversions |
| Set a converted Status by an ordinary write | 400 | `FIELD_INTEGRITY_EXCEPTION`, field Status | assumed; [Lead][lead] says only that it does not convert |
| Write a system-written field | 400 | `INVALID_FIELD_FOR_INSERT_UPDATE` | assumed; as Plan 38 observed for Opportunity |
| `convertedStatus` missing | 400 | `REQUIRED_FIELD_MISSING` | code documented |
| `convertedStatus` unknown or not a converted status | 400 | `FIELD_INTEGRITY_EXCEPTION` | assumed |
| Arguments that exclude or need each other | 400 | `FIELD_INTEGRITY_EXCEPTION` | assumed |
| Opportunity name too long | 400 | `STRING_TOO_LONG` | documented |
| Badly formed ID | 400 | `MALFORMED_ID` | documented |
| Unknown or hidden lead | 404 | `NOT_FOUND` | assumed; the candidate's REST answer |
| Unknown, hidden or unrelated account, contact or opportunity | 400 | `INVALID_CROSS_REFERENCE_KEY` | code documented |
| Missing permission, or no Edit on a readable record | 403 | `INSUFFICIENT_ACCESS_OR_READONLY` | code documented |

Messages are written for the candidate. Each names the argument or field.

The route refuses an unknown argument, a duplicate, a wrong type and a name in
the wrong case with 400 `JSON_PARSER_ERROR` (`assumed`). That includes
`sendNotificationEmail` and the arguments documented as internal or for person
accounts. An empty ID is `MALFORMED_ID`. `null` means that an argument is absent,
and so does an empty `opportunityName`.

## Application

Every row is `assumed`: candidate behavior, designed without the reference UI.

| Question | Decision |
| --- | --- |
| Which leads does the Leads tab list? | Every unconverted lead the user can read. The built-in views All Leads and My Leads of Plan 42 carry this filter. Converted leads stay reachable by link, query, search and Recently Viewed |
| Are leads searchable (Plan 42)? | Yes, as the Plan 42 design says for later track C objects. First and last name count as name fields, as for contacts. LeadStatus and LeadShare are not searchable |
| Who sees Convert? | A user whose describe allows editing leads, on an unconverted lead. Only the server checks Convert Leads and the access to the record, so it can refuse a user who sees the button (D37-09, as G38-08). The dialog shows the refusal and keeps the choices |
| What does the dialog offer? | A new or an existing account, a new contact or an existing one of that account, an opportunity with or without a name of its own, or none, and the converted statuses of LeadStatus. Another owner, an existing opportunity and overwriting the lead source are for API callers. A user who can't create opportunities has to decline the opportunity |
| How is a conversion confirmed? | Only with the Convert button. Enter in a field does nothing, because a conversion can't be undone |
| How is an existing record chosen? | By record ID with suggestions, like every lookup of the app (G36-13) |
| What opens afterwards? | The account. New records belong to the lead's owner; a user who can't see the account stays on the lead, which then shows its links |
| Someone else converted the lead meanwhile? | The dialog closes, and the lead is read again and says so |
| What does a converted lead offer? | Neither Edit nor Convert. Delete follows describe |

## Prefixes

| Object | Prefix | Status | Source / reason |
| --- | --- | --- | --- |
| Lead | `00Q` | documented | [Key prefix list][prefixes] |
| LeadShare | `01o` | assumed | an unofficial public list |
| LeadStatus | `01L` | assumed | candidate value. The same unofficial list gives `01J`, which OpportunityStage already uses here, and the catalog allows one object per prefix (G37-08) |

## Decisions

The plan holds the full table of D37 decisions. Two changed because of this
record:

- **D37-03, statuses.** The plan first named four values from an unofficial page.
  The Salesforce page lists Open, Contacted, Qualified and Unqualified.
- **Addresses.** The plan first filled an address only as a whole. The
  documentation says each empty part is filled.

## Implemented behavior

The code and tests below show what the candidate does. They don't turn an
`assumed` row into an observed Salesforce fact.

| Contract | What is enforced | Code and tests |
| --- | --- | --- |
| Catalog and upgrade | New and upgraded tenants get Lead, read-only LeadStatus, LeadShare, the four target fields and Convert Leads, with forced row-level security. Only the seeded profiles gain access, and edited layouts stay as they are | [seeds](../../internal/metadata/seed_lead.go), [upgrade tests](../../internal/migration/leads_test.go), [catalog tests](../../internal/platform/lead_catalog_test.go) |
| Write rules | An ordinary write can't set a converted Status or one of the five conversion fields. A converted lead refuses every update and stays readable. An update that waited for a conversion sees its result | [hook](../../internal/records/lead.go), [tests](../../internal/platform/lead_write_test.go) |
| Sharing | The organization-wide default is None, Read, Edit or ReadEditTransfer, and the last one is for Lead only. It lets others transfer a lead, not delete it. LeadShare exists under None and Read | [predicates](../../internal/soql/sharing.go), [tests](../../internal/platform/lead_sharing_test.go) |
| Conversion | One transaction. A failure leaves no record, and of two conversions of one lead exactly one succeeds. Existing records only gain empty fields. A record hidden from the caller answers like an unknown one, before the conversion waits for that record's lock (one exception: G37-17) | [conversion](../../internal/records/lead_convert.go), [mapping](../../internal/records/lead_convert_map.go), [result tests](../../internal/platform/lead_convert_test.go), [access tests](../../internal/platform/lead_convert_access_test.go), [concurrency tests](../../internal/platform/lead_convert_race_test.go) |
| Route | The checks of every data request, and only the documented arguments. An unknown one is refused, not ignored. `ownerId` has no effect when no record is created (`assumed`) | [handler](../../internal/platform/http_lead_convert.go), [tests](../../internal/platform/http_lead_convert_test.go) |
| Application | The rows of "Application" above, in five languages | [dialog](../../web/src/records/ConvertLeadDialog.vue), [state](../../web/src/records/convert-state.ts), [tests](../../web/test/convert-lead.test.ts), [its requests against the server](../../internal/platform/lead_app_test.go) |

## Acceptance evidence

Every row passed in its
[first CI run](https://github.com/dneidig/salescompel/actions/runs/47215343860)
on commit `edd05f8`, with all six groups and the combined verdict. The steps are in [candidate-leads.ts](../../compat/clients/node/src/candidate-leads.ts)
and the journeys in [leads.spec.ts](../../web/test/leads.spec.ts). The candidate has
no `convertLead()` (G37-01), so JSforce and simple-salesforce convert through their
generic REST calls.

| Step or journey | What it proves |
| --- | --- |
| `leads/jsforce-describe` | Lead has the recorded fields, LastName and Company are required, the conversion fields are read-only, and Status and LeadStatus have the recorded values, order and flags |
| `leads/jsforce-convert` | A Standard User creates and converts a lead. The lead, account, contact, opportunity and primary contact role read back as mapped |
| `leads/python-convert` | simple-salesforce converts a second lead into the same account and contact without an opportunity. Only empty fields are filled |
| `leads/cli-create` | The Salesforce CLI creates a lead and queries it back as open |
| `leads/converted-refused` | A converted lead refuses an update and a second conversion. An open one refuses a converted Status and IsConverted |
| `leads/jsforce-by-role` | A Read Only user sees a lead but can't convert it. Under a Private default a peer gets the answer for an unknown lead, and converts it after an Edit share. The new records belong to the lead's owner |
| `lead journey en_US`, `lead journey iw` | Create a lead from the Leads tab, use the dialog by keyboard, convert, open the account, contact and opportunity, find the lead read-only and off the list. No accessibility violation with the dialog open |
| `lead converts into existing records` | A refused account ID keeps the dialog and its values. Then the conversion goes into an existing account and contact, without an opportunity |
| `lead converted elsewhere` | Another client converts the lead while the dialog is open. The page says so and becomes read-only |
| `lead read-only view` | A Read Only user sees neither Edit, Convert nor Delete |

A conversion creates records that no create request names. The
[fixture journal](../../compat/clients/node/src/candidate-acceptance-fixtures.ts)
therefore records what a conversion will create before the request goes out, and
cleanup deletes leads first, then opportunities, contacts and accounts.

## Gaps

| ID | Gap | What would settle it |
| --- | --- | --- |
| G37-01 | No SOAP `convertLead()`. Clients use the candidate JSON route | the roadmap's SOAP item, after the first release (§5, item 7) |
| G37-02 | Status list, default and converted flags not observed | query LeadStatus in an authorized org |
| G37-03 | Error codes and messages for conversion and converted leads not observed | provoke each error in an authorized org |
| G37-04 | Contact role, its Role and its primary flag not observed | convert to a new and to an existing opportunity, then query the roles |
| G37-05 | Salesforce lists Create on the five conversion fields. The candidate never accepts them | data load (Plan 45) decides how migrated converted leads arrive |
| G37-06 | Fiscal year settings are not modelled, and the time zone rule is assumed | convert near a quarter's end in an authorized org |
| G37-07 | Two documentation pages disagree on the needed permissions | convert with each permission removed in turn |
| G37-08 | LeadStatus prefix differs from Salesforce | allow shared prefixes in the catalog, if a client needs it |
| G37-09 | View and Edit Converted Leads is not modelled. Nobody can edit a converted lead, and everyone with access can open it | a later permissions plan |
| G37-10 | Field-level security during conversion is assumed: a value is copied only if the caller can read the source and edit the target. A caller who can edit an account and a contact or opportunity, but can't read its AccountId, learns from the answer whether the two belong together | convert as a user without edit on a mapped field |
| G37-11 | The changelog review covered one page | a browser review of the Winter '27 object and Sales release notes |
| G37-12 | Queues, assignment rules, person accounts, campaign members, activities, files, merge, duplicate rules, custom field mapping, record types, notification emails, unread leads, Do Not Call, the opt-out fields, MiddleName and Suffix are not modelled | later plans; campaigns are Plan 41, activities Plan 40 |
| G37-13 | Account, Contact and Opportunity expose no child relationship for leads converted into them. No public page read names one. The catalog still keeps the name Leads for them, so a custom lookup from Lead to one of these objects needs its own child relationship name | describe Account in an authorized org and look for child object Lead |
| G37-14 | `PermissionsConvertLeads` can be read and set on PermissionSet. On Profile it is described, but selecting it fails with a storage error, like the four older permission fields there since Plan 33 | a fix for all five Profile permission fields, outside Plan 37 |
| G37-15 | The lead form lists the converted statuses, because describe does. Saving one is refused on the Status field | hide converted statuses in the form of an unconverted lead |
| G37-16 | Statuses are matched exactly, as for opportunity stages. Status is an unrestricted picklist, so `qualified` is an ordinary value outside the list, and a query for `Status = 'Qualified'` finds it, because SOQL compares picklist values without case. IsConverted, not Status, tells whether a lead is converted | write a case variant in an authorized org and read it back |
| G37-17 | Under a Private default, a record without an owner answers with a server error instead of a refusal, because the access rule has no owner to compare. This is older than Lead and the same for every object. Nothing is shown or changed | a fix of the shared access check, outside Plan 37 |
| G37-18 | Search finds converted leads. Whether Salesforce does is not known | search for a converted lead in an authorized org |

### Questions for one authorized session

1. `SELECT ApiName, MasterLabel, SortOrder, IsDefault, IsConverted FROM LeadStatus`.
2. Lead describe: lengths, labels, flags and picklist values.
3. Convert a lead that has every mapped field set. Read back all records,
   including Salutation, the contact role and the close date.
4. Convert into an account with a partly filled address.
5. Convert into an existing opportunity that already has a primary contact role.
6. Each row of the error table.
7. The same conversion without edit access to one mapped field, then without each
   object permission in turn.
8. `SELECT DefaultLeadAccess FROM Organization`.

## Sources

Read on 2026-12-03. No Salesforce source code, client implementation or
interface asset was inspected or reused.

[convert]: https://developer.salesforce.com/docs/platform/api/guide/sforce-api-calls-convertlead.html
[lead]: https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-lead.html
[leadstatus]: https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-leadstatus.html
[leadshare]: https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-leadshare.html
[organization]: https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-organization.html
[errors]: https://developer.salesforce.com/docs/platform/api/guide/sforce-api-calls-concepts-core-data-objects.html
[fields]: https://help.salesforce.com/s/articleView?id=sales.leads_fields.htm&language=en_US&type=5
[mapping]: https://help.salesforce.com/s/articleView?id=sales.lead_conversion_mapping.htm&language=en_US&type=5
[notes]: https://help.salesforce.com/s/articleView?id=sales.leads_notes.htm&language=en_US&type=5
[howto]: https://help.salesforce.com/s/articleView?id=sales.leads_convert.htm&language=en_US&type=5
[stage]: https://help.salesforce.com/s/articleView?id=000384436&language=en_US&type=1
[defaults]: https://help.salesforce.com/s/articleView?id=000384457&language=en_US&type=1
[owd]: https://help.salesforce.com/s/articleView?id=platform.sharing_model_fields.htm&language=en_US&type=5
[owd-defaults]: https://help.salesforce.com/s/articleView?id=platform.security_sharing_owd_default_settings.htm&language=en_US&type=5
[prefixes]: https://help.salesforce.com/s/articleView?id=000385203&language=en_US&type=1
[changes]: https://help.salesforce.com/s/articleView?id=release-notes.rn_change_log.htm&language=en_US&release=264&type=5
