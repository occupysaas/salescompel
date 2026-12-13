# Tasks: plan-62-validation-rules

See the [implementation plan](../../../docs/superpowers/plans/2026-12-13-plan-62-validation-rules.md).

- [x] Observe the reference org, export the scrubbed cases and write the compatibility record and this change.
- [x] Add the validation context, write functions and multi-rule evaluation to the formula engine.
- [x] Store rules in a catalog table, compile them and cache the compiled rules per catalog revision.
- [x] Enforce active rules on the record write path, with system writes exempt.
- [x] Refuse field deletions and type changes that would break a rule.
- [x] Deploy and retrieve validation rules through the rule table.
- [x] Report rules in the dry run and let data loads opt in to running them.
- [x] Serve the internal API for listing, editing, checking and testing rules.
- [x] Add the Setup area and the validation rules page.
- [x] Add the acceptance step, finish the record and close the change.
