# Tasks: plan-99-ui-api-records

See the
[implementation plan](../../../docs/superpowers/plans/2026-12-23-plan-99-ui-api-records.md).

- [x] Write the compatibility record and this change.
- [ ] Move the `sobjects` routes out of the router, without a change in
      behaviour.
- [ ] Parse the parameters, ids and field paths, with the fixed limits.
- [ ] Build the query tree, the record shape, the `dataType` table and the
      layout fields.
- [ ] Read one record.
- [ ] Read records in a batch.
- [ ] Serve object info: the directory, one object and a batch.
- [ ] Serve picklist values by record type.
- [ ] Serve layouts.
- [ ] Create, update and delete records through the write path.
- [ ] Serve record-ui.
- [ ] Validate real answers against the OpenAPI document.
- [ ] Cover the resources with JSforce.
- [ ] Update the documentation and finish the review.
