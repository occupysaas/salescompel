# Tasks: plan-100-ui-api-lists

See the
[implementation plan](../../../docs/superpowers/plans/2026-12-27-plan-100-ui-api-lists.md).

- [x] Write the compatibility record and this change.
- [ ] Share the REST list view page with the UI API, without a change in
      REST's queries or answers.
- [ ] Find a list view by API name and list a user's recent record ids.
- [ ] Parse paging, names and list parameters, with the fixed limits, and
      build the list and related-list collections.
- [ ] Build List Info and list view summaries from the prepared view.
- [ ] Serve list records by id and by name, by `GET` and `POST`.
- [ ] Serve list-ui and the list view summaries of an object.
- [ ] Serve the recently used lists.
- [ ] Serve the List Info reads: by id, by name, the summaries and a batch.
- [ ] Serve related list info: the layout's lists, one list and a batch.
- [ ] Serve related list records and counts, one list and a batch.
- [ ] Serve lookup suggestions of type `Recent`, `TypeAhead` and `Search`.
- [ ] Validate real answers against the OpenAPI document.
- [ ] Cover the resources with JSforce.
- [ ] Update the documentation and finish the review.
