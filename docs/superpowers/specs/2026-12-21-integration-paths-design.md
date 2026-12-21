# Integration paths: Plans 88–105

Status: requested by the maintainer, 2026-12-21. Short design.

## Intent

Contributors need more claimable work. The maintainer asked to turn roadmap
§5 items 7, 8 and 9 into `path` issues now and to leave item 6 (Apex)
unscheduled for the time being, because it is large. Like Plans 60–87, these
are scheduled ahead of the first release and never hold it up.

Votes: [#91](https://github.com/occupysaas/salescompel/issues/91),
[#92](https://github.com/occupysaas/salescompel/issues/92),
[#93](https://github.com/occupysaas/salescompel/issues/93). They close with
this change (maintainer, 2026-12-21). `demand-tally` reads closed vote issues,
so their votes still count. Budget: 19–33 plans for the three items
([estimates](../../plans/2026-12-12-parity-roadmap-and-estimates.md#plans-to-parity)).

## What exists

- **SOAP:** the partner endpoint serves only `undelete`, `emptyRecycleBin`,
  `getDeleted` and `getUpdated`, with an OAuth token as the session (D30-28).
  There is no SOAP `login`, no write call and no enterprise endpoint. The
  Metadata API SOAP endpoint is separate and works. Bulk API 1.0 is a gap
  (G32-16), and Data Loader has never been run (G44-04).
- **Events:** Plan 32's job outbox (`sc_bulk.job_events`) has no reader
  (G32-05). Platform event objects (`__e`) are refused as an unsupported
  object kind. Outbound messages are stored and never sent (G73-02), and
  processes started by a platform event don't run (G74-06).
- **Integration surfaces:** reports and dashboards have only candidate routes
  (G43-01). There is no UI API, GraphQL or Chatter. Named Credentials and
  other integration settings are stored and reported as `integration-not-run`.

## Approaches

1. **One new track per item (chosen).** Item 7 is a chain (a SOAP client must
   log in before it can write, and Data Loader needs both SOAP and Bulk 1.0);
   item 8 has one foundation (the event bus) that four plans fan out from;
   item 9's surfaces touch different code and mostly stand alone. Three
   tracks keep each item's ordering rule simple.
2. **Fold them into existing tracks** (SOAP into R, events into G, the rest
   into A). Those tracks are sequential and finished, and track A is
   maintainer-only at its root. Rejected.
3. **One plan per roadmap item.** Each item is 4–14 plans of estimated work
   across unrelated protocols. Rejected.

## The split

| Track | Plans |
|---|---|
| L — SOAP and Data Loader | 88 SOAP login, describe and queries → 89 SOAP writes → 92 Data Loader (needs 89 and 91); 90 Enterprise WSDL (needs 89) and 91 Bulk API 1.0 independent |
| V — Events | 93 Event bus and platform events; then 94 Pub/Sub API, 95 Change Data Capture, 96 Streaming API (CometD), 97 Event-triggered flows and processes, independent once 93 merges; 98 Outbound messages independent |
| I — Integration surfaces (each independent) | 99 UI API records; 100 UI API lists (needs 99); 101 GraphQL (needs 99); 102 Reports API; 103 Chatter and Connect; 104 Named Credentials and callouts; 105 External Services (needs 104) |

18 plans: 5 for item 7 (budget 4–7), 6 for item 8 (7–12) and 7 for item 9
(8–14). The rest of each budget is reserve for splitting a Full plan. Plans
88, 93, 94, 99, 101, 103, 104 and 105 are **Full** and need their own design
first. Plans 88, 91, 93, 98, 99, 102, 103 and 104 need nothing open. Issues
are #184–#201.

## Decisions

- **Item 6 (Apex) was left out at first** (maintainer, 2026-12-21), then scheduled the same day as Plans 106–123 ([design](2026-12-21-apex-paths-design.md)).
- **Vote issues close once scheduled**, with a comment linking the plans, as
  for items 1–5.
- **New labels `track:l`, `track:v`, `track:i`.** *(Call made in drafting.)*
- **"Jobs" in item 8 is the transactional outbox publisher**, built in Plan 93
  and closing G32-05. *(Call made in drafting.)*
- **Outbound messages belong to item 8** and don't need the event bus, so
  Plan 98 can start now. *(Call made in drafting.)*
- **Chatter feeds come with Connect REST** (Plan 103), because Connect's
  main resources are feeds and SalesCompel has none. *(Call made in drafting.)*
- **GraphQL mutations stay out** of Plan 101 unless its design finds them
  small. *(Call made in drafting.)*
- **Data Loader runs unmodified** in CI acceptance as a black box, like the
  other clients (CLEAN_ROOM.md). *(Call made in drafting.)*

## Risks

- Outbound messages and callouts (Plans 98, 104) make the server call
  customer endpoints, and Plan 104 stores secrets. Both designs need a
  security section.
- The Pub/Sub proto repository was archived on 2026-08-08; Plan 94 must pin
  the interface from a verified source.
- The reference trial org expires on 2027-01-03. SOAP, event and Chatter
  observations need a Developer Edition org, and a usable session id for SOAP
  captures (G30-01, G47-02).
- `internal/demand/map.json` still lists these items; leave it, since votes
  on closed issues still count.
