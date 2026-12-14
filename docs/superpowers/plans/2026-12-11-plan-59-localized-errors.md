# Plan 59 — Localized error messages implementation plan

Design: [2026-12-11-plan-59-localized-errors-design.md](../specs/2026-12-11-plan-59-localized-errors-design.md).

- [x] **Task 1 — Codes and places.** List the codes the app can receive and every place that shows one; record them in the compatibility record.
- [x] **Task 2 — Mapping.** `web/src/error-messages.ts` and `web/src/app/ErrorText.vue`.
- [x] **Task 3 — Banners and field errors.** Record form, field input, record page, close-stage dialog, object list, related lists, notes and attachments, recycle bin, add to campaign, list view editor, lead conversion, reports and dashboards.
- [x] **Task 4 — Catalogs.** `error.unknown` and 52 `error.<CODE>` keys in `locales/messages/{en_US,de,fr,pt_BR,iw}.json`.
- [x] **Task 5 — Tests.** `web/test/error-messages.test.ts`; update `form.test.ts`, `list-view-editor.test.ts`, `campaign-review.test.ts`, `object-list-view.test.ts` and `form.spec.ts`. Check: `npm test`, `vue-tsc --noEmit`, `vite build` in `web/`.
- [x] **Task 6 — Records.** Plan 36 gap G36-05 closed, paths README, roadmap record, OpenSpec tasks.
