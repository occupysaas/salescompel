# Sales features and cutover paths: Plans 78–85

Status: approved by the maintainer, 2026-12-15. Short design.

## Intent

Roadmap §5 items 1–3 are scheduled as Plans 60–77, and every Flow-track
item waits on Plan 66. Contributors need more claimable work. Items 4 and 5
come next in the §5 order: the sales features some orgs need, and the
deltas and cutover rehearsal that live migrations of busy orgs need. Like
Plans 60–77, they are scheduled ahead of the first release and never hold
it up.

Votes: [#88](https://github.com/occupysaas/salescompel/issues/88),
[#89](https://github.com/occupysaas/salescompel/issues/89). Budget: 9–15
plans for the two items
([estimates](../../plans/2026-12-12-parity-roadmap-and-estimates.md#plans-to-parity)).
Voting on items 1–3 ([#85](https://github.com/occupysaas/salescompel/issues/85),
[#86](https://github.com/occupysaas/salescompel/issues/86),
[#87](https://github.com/occupysaas/salescompel/issues/87)) closed on
2026-12-15 because they are scheduled, and #88 and #89 close with this
change. `demand-tally` reads closed vote issues, so their votes still count.

## What exists

- Multi-currency (Plan 54) and single email sending (Plan 52) have shipped,
  so item 4 is Person Accounts, the rest of email, forecasting and
  territories.
- Extraction (Plan 47), the dry run (44), loads (45) and reconciliation and
  export (46) have shipped. A rerun of a load skips rows it already has and
  never updates them, and extraction always takes everything (G47-14).

## Approaches

1. **Item 4 as independent track C items, item 5 as a track D sequence
   (chosen).** Each sales feature touches its own objects, so they can run
   in parallel like the other CRM objects. Deltas build on each other:
   extraction, then load, then the rehearsal that uses both.
2. **A new track per item.** Adds labels and rules for no gain: track C's
   "each item independent" rule and track D's order already fit.
3. **One plan per item.** Item 4 alone would be a dozen tasks across four
   unrelated features. Rejected.

## The split

| Track | Plans |
|---|---|
| C — CRM objects (each independent) | 78 Person Accounts; 79 Email templates and attachments; 80 Email deliverability and list email (needs 79); 81 Collaborative forecasting; 82 Enterprise Territory Management |
| D — Data in and out | 83 Delta extraction → 84 Delta load → 85 Cutover rehearsal |

Eight plans, inside the 9–15 budget with room to split a Full plan if its
design asks for it. Plans 78, 81, 82 and 84 are **Full** and need their own
design first. Plans 78, 79, 81, 82 and 83 need nothing open.

## Decisions

- **Scheduled ahead of the first release** by maintainer decision. They
  never hold up the release.
- **Vote issues close once an item is scheduled**, with a comment linking
  its plans (maintainer, 2026-12-15).
- **No new track labels:** `track:c` and `track:d`. *(Call made in drafting.)*
- **Forecasts by territory** wait for both Plans 81 and 82, as a later
  plan. *(Call made in drafting.)*

## Risks

- Person Accounts and territories reach into Account, Contact and sharing
  everywhere; their designs must list every write and read path.
- The reference trial org expires on 2027-01-03. Person Accounts and
  Territory Management may need orgs with those features enabled; where
  none is available, Task 1 follows the documentation and logs the gap.
