# Duplicate and matching rules

## Why

Duplicate rules are on by default in new Salesforce orgs, so most orgs have them. SalesCompel stores them but never runs them, and the dry run reports every active one as a blocker (`duplicate-rule-inactive`).

## What Changes

Run duplicate rules when a record is created or edited, at the documented point in the order of execution: the standard account, contact and lead rules, and deployed rules with exact and fuzzy matching methods, same-object or cross-object. A blocked or alerted save fails with `DUPLICATES_DETECTED` and a `duplicateResult`; `Sforce-Duplicate-Rule-Header: allowSave=true` accepts an alert. The app shows the possible duplicates and offers to save anyway. Deploy checks the rules, retrieve returns them with the standard ones, and the dry run reports them as supported.

## Impact

No migration: the rules stay in the metadata component store. **Behavior change on upgrade:** the standard rules are active in every tenant, and duplicate rules that were only stored start to run, so API callers that create look-alike accounts, contacts or leads get `DUPLICATES_DETECTED` until they send the header or the rule is switched off. Fuzzy matching is SalesCompel's own and differs from Salesforce's in the cases the [compatibility record](../../../docs/compat/plan-77-duplicate-rules.md) lists, with the other gaps (no duplicate record sets, no rule conditions, no match-key index).
