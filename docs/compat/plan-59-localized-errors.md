# Plan 59 — Localized error messages in the app

Closes G36-05 in the [Plan 36 record](plan-36-application-shell.md). This plan
changes the web app and the message catalogs only. The API keeps its English
messages, which follow Salesforce's.

## Task 1 — The codes the app can receive, and where each is shown

The app keeps only the error code of a failed request (`ApiError.code` in
`web/src/api.ts`); it drops the server's message, because a message can
contain private values. Three routes are the exception and keep the message:
reports, dashboards and lead conversion, and the "already a campaign member"
answer.

Before this plan, these places showed "The request failed." followed by the
raw code:

| Place | File | What it showed |
|---|---|---|
| Record form banner | `records/RecordForm.vue` | generic sentence + code |
| Record form field errors | `records/FieldInput.vue` | the code alone |
| Record page banner and stage error | `records/RecordView.vue` | generic sentence + code; code alone |
| Close-stage dialog | `records/CloseStageDialog.vue` | the code alone |
| Object list | `records/ObjectListView.vue` | generic sentence + code |
| Related lists | `records/RelatedTable.vue` | generic sentence + code |
| Notes and attachments (list and download) | `records/NotesAttachmentsList.vue` | generic sentence + code |
| Recycle bin banner | `records/RecycleBin.vue` | generic sentence + code |
| Add to campaign | `records/AddToCampaign.vue` | generic sentence + code |
| Campaign member status picker | `records/FieldInput.vue` | generic sentence + code |
| List view editor | `records/ListViewEditor.vue` | list view sentence + code |
| Lead conversion | `records/LeadConvertForm.vue` | server sentence, or the code |
| Reports and dashboards | `analytics/*.vue` | server sentence, or the code |

The codes come from three sources: the API (`grep` of the status codes the
server packages return), the app itself (`REQUEST_FAILED`, `SESSION_EXPIRED`
and the `INVALID_*` checks it makes before a request), and Plan 57's
`CIRCULAR_DEPENDENCY`. The 52 codes with a catalog sentence are listed in
[web/src/error-messages.ts](../../web/src/error-messages.ts), grouped by kind.

Already localized before this plan, and unchanged: the record access denials
(`record.editDenied`, `record.deleteDenied`), the quote limit, the recycle
bin's per-row results, the list view filter error and the campaign access
denial.

## Decisions

| ID | Decision |
|---|---|
| D59-01 | One mapping, `errorKey(code)`, gives the catalog key `error.<CODE>` for a known code and `error.unknown` otherwise. One component, `ErrorText`, renders it. Every place in the table uses one of the two. |
| D59-02 | A known code shows its sentence alone. The raw code is no longer shown. |
| D59-03 | An unknown code shows the generic sentence followed by the code, so the user can report it. The banner is never blank. |
| D59-04 | A value that is not a code is a sentence the server sent on one of the routes that keep it. It is shown as is: it adds detail the code can't give. |
| D59-05 | Sentences take no parameters and name no field. An inline field error sits under its field, and a banner applies to the whole form, so one sentence works in both places. |
| D59-06 | The more specific messages that already existed win over the mapping (the list in Task 1). |
| D59-07 | The list of codes is closed and checked: a unit test fails when a code lacks a sentence in any catalog, when a sentence contains a code or a placeholder, or when a catalog has an `error.` key the app can't show. |

## Gaps

| # | Gap | What would settle it |
|---|---|---|
| G59-01 | The API's own error messages stay in English (out of scope) | A later plan, if wanted |
| G59-02 | The server's field-level message is still dropped on most routes, so a sentence can be less specific than the server's (for example which limit a number broke) | Pass through messages the server marks safe |
| G59-03 | The de, fr, pt_BR and iw sentences were written with the catalogs' existing terms and have not been reviewed by a native speaker | Review by a native speaker |
| G59-04 | The dry-run report's language (G44-11) and new languages stay out of scope | Their own plans |
| G59-05 | Not checked in a running app; the browser spec `web/test/form.spec.ts` covers it in CI | CI |

## Evidence

- [error-messages.test.ts](../../web/test/error-messages.test.ts) — the mapping, the fallback, and every code in every catalog.
- [form.test.ts](../../web/test/form.test.ts), [list-view-editor.test.ts](../../web/test/list-view-editor.test.ts), [campaign-review.test.ts](../../web/test/campaign-review.test.ts), [object-list-view.test.ts](../../web/test/object-list-view.test.ts) — the banners.
- [catalog-complete.test.ts](../../web/test/catalog-complete.test.ts) — the translated catalogs have every key.
