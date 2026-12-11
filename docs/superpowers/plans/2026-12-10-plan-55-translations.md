# Plan 55 — Complete translations in existing catalogs: plan

Design: [spec](../specs/2026-12-10-plan-55-translations-design.md). Record:
[compatibility record](../../compat/plan-55-translations.md).

- [x] 1. Observation: count missing and unknown keys per catalog, find the
  existing check, write the compatibility record and OpenSpec change.
- [x] 2. Fill de, fr, pt_BR and iw.
- [x] 3. Term review and fixes (D55-05 to D55-08).
- [x] 4. Mark the four languages `complete`; add
  `web/test/catalog-complete.test.ts`; show that both checks fail when a key
  is removed.
- [x] 5. Run the web tests, the validator and the file-size check; update the
  paths index and roadmap; open the pull request.
