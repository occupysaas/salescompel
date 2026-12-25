# Tasks: plan-99-ui-api-records

See the
[implementation plan](../../../docs/superpowers/plans/2026-12-23-plan-99-ui-api-records.md).

- [x] Write the compatibility record and this change.
- [x] Move the `sobjects` routes out of the router, without a change in
      behaviour.
- [x] Parse the parameters, ids and field paths, with the fixed limits.
- [x] Build the query tree, the record shape, the `dataType` table and the
      layout fields.
- [x] Read one record.
- [x] Read records in a batch.
- [x] Serve object info: the directory, one object and a batch.
- [x] Serve picklist values by record type.
- [x] Serve layouts.
- [x] Create, update and delete records through the write path.
- [x] Serve record-ui.
- [x] Validate real answers against the OpenAPI document.
- [x] Cover the resources with JSforce.
- [ ] Update the documentation and finish the review.
