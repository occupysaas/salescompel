# Home pages with charts

Draft of 2026-12-24, waiting for the maintainer's approval. Roadmap item 19,
[#257](https://github.com/occupysaas/salescompel/issues/257), for `0.2.0`.

## Why

Home is a list of every object. It says nothing about the business. The
maintainer wants Home to sum up Sales, Marketing and Service with useful
charts, a home page for each area, and today's list moved to Settings.

## Goals

- A person who signs in sees what needs attention today, without building a
  report first.
- Each area has a page that answers its own daily questions.
- Every number links to the records or the page behind it, where there is one.

## Not in this plan

- Choosing, moving or adding cards. Dashboards already do that.
- Cases. Service gets them with roadmap item 14.
- New server endpoints, or numbers stored ahead of time.

It has failed if a page shows a number the person can't check, or hides an
error behind a zero.

## Getting there

| Page | Address | How to open it |
| --- | --- | --- |
| Home | `#/` | The Home tile, as now |
| Sales home | `#/sales` | First entry of the Sales menu |
| Service home | `#/service` | First entry of the Service menu |
| Marketing home | `#/marketing` | First entry of the Marketing menu |
| Settings home | `#/settings` | First entry of the Settings menu |

A tile still shows its menu and leaves the page alone, as `docs/ui-ux.md`
says. Setup keeps its page and its access check.

## Mine or everyone

Sales home and Home have a **Mine / All** switch in the title row. All means
every record the person may see, so sharing still applies. It starts at Mine,
is remembered in the browser, and is shared by both pages. Tasks and the
forecast are always the person's own, and their cards say so. Marketing and
Service have no switch: campaigns and new leads are usually shared work.

## The pages

### Home

```text
Home                                             [Mine | All]
+----------------+ +----------------+ +----------------+
| Open pipeline  | | Closing this   | | New leads this |
| $1.2M          | | month  $310K   | | month  48      |
| 37 deals       | | 9 deals        | |                |
+----------------+ +----------------+ +----------------+
+---------------------------+ +------------------------+
| Sales: won by month       | | Marketing: new leads   |
| (columns, 6 months)       | | by source (bars)       |
+---------------------------+ +------------------------+
+---------------------------+ +------------------------+
| My tasks, due or overdue  | | Items to approve       |
+---------------------------+ +------------------------+
| Service: recently viewed contacts and accounts       |
+------------------------------------------------------+
```

### Sales home

- Figures: open pipeline, closing this month, won this month.
- Chart: open pipeline by stage, in the order of the stages.
- Chart: won amount by month, this month and the five before it.
- My forecast this month: closed, commit, best case and pipeline, and the
  quota when there is one. Links to Forecasts.
- Deals closing this month: the next five by close date, overdue ones marked.
- My tasks, due or overdue: five, with a link to each.

### Marketing home

- Figures: active campaigns, new leads this month, leads not yet converted.
- Chart: new leads by source this month.
- Chart: new leads per week, the last eight weeks.
- Active campaigns: five, with their leads and responses.
- List emails: the last five, with their counts. Links to List emails.

### Service home

Until Cases exist: recently viewed contacts and accounts, my tasks due or
overdue, and the buttons New Contact and New Account. It names no feature
that doesn't exist yet.

### Settings home

The list of objects from today's Home. People with access to Setup also get
links to Setup, Flows, Workflow rules and Assignment rules.

## Behaviour

- **Loading:** each card has its own spinner and keeps its height.
- **Errors:** a card that fails shows its error and Retry. The others stay.
- **Nothing to show:** a card says so in words. A sum over no records reads
  as zero with "no deals", not as a blank.
- **Access:** a card whose object or field the person can't read is left
  out. When none is left, the page says so and links to the menu.
- **Freshness:** the numbers load when the page opens and with Refresh. They
  don't update by themselves.
- **Money:** totals are in the organization's main currency, as the query
  engine converts them. A single deal shows its own currency.
- **"This month"** follows the person's time zone, because the server
  resolves the date words in the query.

## Charts

- Every chart shows one measure in one color, so none needs a legend. The
  categories are named on the axis.
- Months and weeks are columns; stages and sources are horizontal bars,
  because their names are long.
- More than seven sources: the six largest, then "Other". Records without a
  source are shown as "None".
- One new color token, `--p-chart`, for both themes, with at least 3:1
  contrast. Red stays for links and buttons and green for the selection.
- Pointing at or focusing a bar shows its exact value. Each chart can be
  switched to a table with the same numbers.
- Charts mirror in right-to-left languages. Text is localized in every
  catalog.

## Data

SOQL through the existing REST API, one Batch request per page (a batch holds
25; the largest page needs about ten). List emails and items to approve use
their existing endpoints. Every query was tried as a Standard User on
2026-12-24 and answered 200. For example:

| Card | Query |
| --- | --- |
| Pipeline by stage | `SELECT StageName, COUNT(Id) n, SUM(Amount) total FROM Opportunity WHERE IsClosed = false GROUP BY StageName` |
| Won by month | the same sum by `CALENDAR_YEAR(CloseDate), CALENDAR_MONTH(CloseDate)`, where `IsWon = true` |
| New leads by source | `SELECT LeadSource, COUNT(Id) n FROM Lead WHERE CreatedDate = THIS_MONTH GROUP BY LeadSource` |
| My forecast | `ForecastingItem` for the person and this month's period, as the Forecasts page reads it |

Mine adds `OwnerId = '<the person>'`. Each part of a batch has its own status,
which is what gives each card its own error.

## Approaches

1. **Fixed pages over the existing queries (recommended).** Web only. Access
   rules, currencies and time zones are already right on the server. Cost:
   people can't rearrange cards.
2. **Ready-made dashboards** shown as home pages. People could edit them, but
   dashboards hold only figures, tables and bars over reports, with no tasks,
   approvals or forecast, and every organization would need them installed.
3. **A new summary endpoint.** One small answer per page, but it repeats rules
   the query engine already has and must be kept in step with them. Worth it
   only if the pages prove slow.

## Tests

- Unit: queries for Mine and All, missing months filled with zero, "Other",
  cards left out without access, one failed card among good ones, empty data.
- Playwright: each page by role in both themes, right to left and on a narrow
  screen; the switch is remembered; the accessibility check.
- No time limits, as `AGENTS.md` says.

## Left to the builder

The exact shade, card heights, file layout, and splitting the work into
tasks. `docs/ui-ux.md` gets a short section on home pages and charts.
