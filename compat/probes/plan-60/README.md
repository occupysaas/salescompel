# Plan 60 formula probe

This probe produced `internal/formula/testdata/corpus/*.json`. Findings are in
[docs/compat/plan-60-formula-engine.md](../../../docs/compat/plan-60-formula-engine.md).
It runs against the reference org alias `salescompel-reference-admin-fresh`
with the Salesforce CLI (`sf`), as an unmodified client. Run every command
from this directory unless a step says `phase2/`. Raw captures (`*.json`
state files, `ids.json`) hold record IDs. They stay local and are never
committed.

Phase 1 hosts the probe fields on **Contact**, because the edition allows no
custom object. Phase 2 hosts them on **Account**, because Contact had no free
custom-field slots left after phase 1.

## Phase 1 — value cases on Contact (2026-12-13)

1. **Inputs and access.** Run `python3 gen_base.py && python3 permset.py`.
   Then run `sf project deploy start -o salescompel-reference-admin-fresh -d force-app`.
   This creates the nine input fields on Contact, `Account.Acct_Num__c` and
   the permission set `SC_Formula_Probe_Access`. Then assign the permission
   set to the running user with
   `sf org assign permset -n SC_Formula_Probe_Access -o salescompel-reference-admin-fresh`.
2. **Records.** Run `python3 insert.py`. It creates the 2 Accounts and 7
   Contacts from `records.py` and writes `ids.json`.
3. **Value cases.** Run `python3 run.py cases state.json`. The runner
   redeploys the 16 formula slots `F000__c`–`F015__c` with the next 16
   cases, queries the 7 Contacts, and records each value. This first
   invocation skips the five boundary cases at the end of `cases.py`
   (marked `helpers`). They need the helper formulas of step 6 and run in
   step 7 with `HELPERS=1`. A case that fails
   to compile is recorded as a problem, taken out, and the batch is
   redeployed. The run resumes from `state.json`.
4. **Errors and blanks.** Run `python3 run.py disc_cases disc_state.json`.
   It reruns every case that came back `null` (and the errors group's
   Checkbox cases) as a discriminator formula.
5. **Time zone.** Run `python3 tz_switch.py Asia/Tokyo`, then
   `python3 run.py tz_cases tokyo_state.json`, then
   `python3 tz_switch.py America/Los_Angeles`.
6. **Single-case problem dry runs.** Each case goes alone into slot 0, so
   attribution is exact. Nothing is saved.
   - Run `BATCH=1 python3 dry.py problems3 prob3_state.json`. These are the
     breadth paths; they use Contact-only relationships and are not in the
     corpus.
   - Run `python3 setup_helpers.py`. It is a real deploy and puts helper
     formulas in slots 12–15.
   - Run `BATCH=1 python3 dry.py problems4 prob4_state.json`. It covers
     per-object relationship counting and literal-helper size, which are
     record-only, plus a self cycle.
   - Run `python3 setup_helpers2.py`. It is a real deploy and puts the
     1,117-character `F014__c` helper in slot 14.
   - Run `BATCH=1 python3 dry.py problems5 prob5_state.json`. It covers
     compiled size.

   Do not run `run.py` between `setup_helpers*.py` and the dry runs that
   need the helpers. `run.py` overwrites slots 0–15.
7. **Boundary value cases.** These are the five `helpers` entries at the
   end of `cases.py`, which need the helpers in slots 12–14. Run
   `python3 setup_helpers2.py` first. Then run
   `HELPERS=1 python3 run.py cases state.json`. It runs only those cases and
   uses only slots 0–11. Then run
   `python3 run.py disc_cases disc_state.json`.
8. **Portable relationship limit.** Reset every slot to `1` with a real
   deploy. The relationship chains left in the slots would otherwise count
   toward the object's relationship limit. Then run
   `BATCH=1 python3 dry.py problems7 prob7_state.json`.
9. **Cleanup.** Delete the 7 Contacts and 2 Accounts with
   `sf data delete record -s <object> -i <id>`. Delete the
   PermissionSetAssignment record. Then run
   `sf project deploy start --metadata-dir destroy` (25 Contact fields,
   `Acct_Num__c` and the permission set). Confirm with a describe call on
   Contact and Account.

Phase 1 multi-case problem batches (`python3 dry.py problems …` with the
default batch of 16) are superseded by phase 2. An earlier `dry.py` read
results by batch position rather than by slot, which misattributed the
explicit-slot cycle cases. The current `dry.py` looks results up by the
deployed slot and flags failures it can't attribute.

## Phase 2 — fix round 1 on Account (2026-12-13)

Run from `phase2/`:

1. Run `python3 p1_inputs.py`. It is a real deploy that creates `Num__c`,
   `Text__c`, `Check__c`, `Pick__c` and `Account__c` (an Account lookup,
   `Account__r`) on Account.
2. Run `python3 p2_problems.py`. It dry-runs every case in `../problems.py`
   and `../problems2.py` **one case per deploy** as the new field
   `Account.P000__c`, and writes `p2_problems.json`.
3. Run `python3 p3_cycles.py`. It makes a real deploy of `F000__c = 1` and
   `F001__c = F000__c + 1`. It then tries the cycles as a dry run and as a
   real deploy (the real deploys are rejected and roll back), and writes
   `p3_cycles.json`. This file is what `gen_corpus.py` reads for the cycle
   cases.
4. Assign the permission set with
   `sf org assign permset -n SC_Formula_Probe_Access -o salescompel-reference-admin-fresh`.
   Then run `python3 p4_precedence.py`. It creates a new Account
   `SC Probe Prec` and redeploys `F000__c` and `F001__c` with two
   precedence cases at a time. It reads them over REST and writes
   `p4_precedence.json`. Finally it deletes only the Account ID it created,
   even when a step fails, and stops with an error if that delete fails. It
   never touches an existing Account with the same name.
5. Run `python3 p5_cleanup.py`. It deletes the permission set assignment,
   then removes the five inputs, `F000__c`, `F001__c` and the permission
   set in a destructive deploy.

## Export

From this directory, run
`python3 gen_corpus.py ../../../internal/formula/testdata/corpus`.

Deleted custom fields stay in the org's deleted-fields list until Setup
erases them or Salesforce erases them automatically (about 15 days). The
API refuses to purge them in this org.
