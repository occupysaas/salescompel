# Home Pages Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Give Home, Sales, Service, Marketing and Settings a home page each, with figures, charts and lists.

**Architecture:** Web only. A page is a list of cards. One composite Batch request runs a page's SOQL; each part's status becomes its card's state. Query text and row shaping are pure TypeScript, tested with Node; Vue components stay thin.

**Tech Stack:** Vue 3.5, vue-router, vue-i18n, Pinia, inline SVG, Node test runner, Playwright.

**Spec:** `docs/superpowers/specs/2026-12-24-home-pages-design.md`

## Global Constraints

- No server change and no new package.
- Follow `docs/ui-ux.md`: `LoadingSpinner`, `RequestError`/`ErrorText`, `p-title`, `p-primary`, `p-panel`.
- Every string is in all five catalogs in `locales/messages/` (`en_US`, `de`, `fr`, `iw`, `pt_BR`).
- Chart color: `--p-chart`, `#2a78d6` light and `#3987e5` dark (validated against `#fff` and `#121212`). Text never uses it.
- No source file over 500 lines. No test fails because a machine is slow.
- Commits are signed off (`git commit -s`).
- Addresses: `/`, `/sales`, `/service`, `/marketing`, `/settings`.
- The scope preference is `salescompel.homeScope`, `mine` (default) or `all`.

## Review Focus

- An organization with no records: figures read zero with words, charts say there is nothing to show, nothing is `NaN` or `null`.
- A person who can't read Opportunity or its Amount: those cards are absent and the others work.
- An organization with several currencies: totals carry the main currency, single deals their own.
- The last day of a month in a time zone far from the browser's: the months and "this month" follow the person's time zone.
- Switching Mine/All or leaving the page while a request runs: a late answer never replaces a newer one.

---

### Task 1: Cards from one Batch request

**Files:** Create `web/src/home/home-api.ts`; test `web/test/home-api.test.ts`

**Interfaces:**
- Produces: `type Row = Record<string, any>`; `type CardResult = { state: 'ok'; rows: Row[] } | { state: 'hidden' } | { state: 'error'; code: string }`; `runCards(queries: Record<string, string>, request?: Request): Promise<Record<string, CardResult>>`

- [ ] **Step 1: Failing tests**
  - `sends one batch with every query`: two queries give one `POST composite/batch` with `haltOnError: false` and URLs `v65.0/query?q=<encoded>`, in key order.
  - `each part has its own state`: statuses 200, 400 `INVALID_FIELD`, 400 `INVALID_TYPE` and 500 give `ok`, `hidden`, `hidden` and `error` with the code.
  - `more than 25 queries is refused` before any request. `no queries sends nothing` and gives `{}`.
  - `a failed batch rejects`: the `ApiError` reaches the caller.
- [ ] **Step 2:** `cd web && node --experimental-strip-types --test test/home-api.test.ts`. Expected: FAIL, module not found.
- [ ] **Step 3:** Implement `runCards`. A result part is `{ statusCode, result }`; an error's `result` is a list whose first entry has `errorCode`.
- [ ] **Step 4:** Run again. Expected: PASS. Then check the request shape against a real server: add `TestHomePageQueries` in `internal/platform/home_queries_test.go`, which posts Task 2's queries as a Standard User (written in Task 2).
- [ ] **Step 5:** Commit "Run a page's queries in one batch".

### Task 2: Queries and shaping

**Files:** Create `web/src/home/home-queries.ts`, `web/src/home/home-shape.ts`, `internal/platform/home_queries_test.go`, `internal/platform/testdata/home/queries.json`; test `web/test/home-queries.test.ts`, `web/test/home-shape.test.ts`

**Interfaces:**
- Produces: `type Scope = 'mine' | 'all'`; `interface HomeContext { userId: string; scope: Scope; today: string /* YYYY-MM-DD, person's time zone */ }`; `homeQueries(c)`, `salesQueries(c)`, `marketingQueries(c)`, `serviceQueries(c)`, each `Record<string, { object: string; soql: string }>`; `todayIn(timeZone: string, now: Date): string`
- Produces: `interface Point { label: string; value: number; count?: number }`; `byStage(rows, stages: string[]): Point[]`; `lastMonths(rows, today, n): Point[]` (label `YYYY-MM`); `lastWeeks(rows, today, n): Point[]` (label is the week's Sunday, `YYYY-MM-DD`); `topSources(rows, max): Point[]`; `figure(rows): { value: number; count: number }`

- [ ] **Step 1: Failing tests**
  - Mine adds `OwnerId = '<userId>'` to every Opportunity and Lead query on Home and Sales; All doesn't. Tasks and forecast have it in both. Marketing and Service never change with the scope. A user ID is reduced to letters and digits.
  - `todayIn('Pacific/Kiritimati', new Date('2026-12-31T11:00:00Z'))` is `2027-01-01`.
  - `lastMonths` for `2026-02-10` and 6 starts at `2025-09`, ends at `2026-02`, and fills absent months with 0.
  - `lastWeeks` puts a Sunday in its own week and a Saturday in the week before; 8 points.
  - `topSources` with 9 sources gives 6 and then `other`, whose value is the sum of the rest; exactly 7 stay 7; a null source is `none`.
  - `byStage` follows the given order; a stage not in it goes last.
  - `figure([{ n: 0, total: null }])` is `{ value: 0, count: 0 }`.
- [ ] **Step 2:** Run both files. Expected: FAIL.
- [ ] **Step 3:** Implement. Won by month: `CloseDate >= LAST_N_MONTHS:5 AND CloseDate <= THIS_MONTH`. Leads by week: `CreatedDate >= LAST_N_WEEKS:7`, grouped by `DAY_ONLY(convertTimezone(CreatedDate))`. Stages: `SELECT MasterLabel FROM OpportunityStage WHERE IsActive = true ORDER BY SortOrder`. Forecast: as in `forecast-api.ts`, with `monthPeriodId`. Deal and task lists take 5 rows plus one, to know whether there are more.
- [ ] **Step 4:** A Node test writes nothing but compares every query, for a fixed context, with `internal/platform/testdata/home/queries.json`. `TestHomePageQueries` posts that same file through `composite/batch` as a Standard User and expects 200 for each part, then seeds two won and two open opportunities and three leads, and checks the sums, counts and months. If the server refuses a query, change the query, not the server.
- [ ] **Step 5:** Run the Node tests and `go test -count=1 ./internal/platform -run TestHomePageQueries` with the test database. Expected: PASS. Commit "Write the home page queries".

### Task 3: The chart

**Files:** Create `web/src/home/HomeChart.vue`, `web/src/home/chart-layout.ts`; modify `web/src/theme.css`; test `web/test/chart-layout.test.ts`, `web/test/home-chart.test.ts`

**Interfaces:**
- Consumes: `Point`, `barLayout` from `analytics/dashboard-state.ts`
- Produces: `<HomeChart :points :title :kind="'columns' | 'bars'" :format="(value: number) => string" :label="(point: Point) => string" :rtl />`; `columnLayout(points, rtl): { x: number; width: number; height: number }[]` in percent

- [ ] **Step 1: Failing tests**
  - `columnLayout`: heights are proportional, the largest is 100, all zero gives 0 and no `NaN`, and right to left mirrors `x`.
  - Render: the chart is a `figure` named by its title; each bar is focusable and named "label: value"; the Table button switches to a table with the same rows and back, and says so with `aria-pressed`; a label containing `<b>` shows as text; no points shows the empty text.
- [ ] **Step 2:** Run. Expected: FAIL.
- [ ] **Step 3:** Implement with inline SVG: one color, 4px rounded data ends, 2px gaps, a hairline baseline. Bars show label and value beside them. Columns label the axis and the largest column; pointing at or focusing one shows a tooltip with the value first. The hit area is the column's full height. Add `--p-chart` to all three theme blocks.
- [ ] **Step 4:** Run. Expected: PASS. Commit "Add the home page chart".

### Task 4: Page state and cards

**Files:** Create `web/src/home/home-state.ts`, `HomeCard.vue`, `HomeFigure.vue`, `HomeList.vue`, `ScopeSwitch.vue`; modify `web/src/stores/preferences.ts`; test `web/test/home-state.test.ts`, `web/test/home-cards.test.ts`

**Interfaces:**
- Consumes: `runCards`, the query builders, `objects` from `app/catalog`
- Produces: `class HomeState { cards; loading; error; load(queries); retry(key); cancel() }`; `<HomeCard :title :to? :result :loading @retry>` with a default slot for `ok`; store field `homeScope`

- [ ] **Step 1: Failing tests**
  - Queries on objects the catalog doesn't list are not sent, and their cards are `hidden`.
  - A second `load` wins over a slower first one; nothing changes after `cancel`.
  - `retry(key)` sends that query alone and leaves the other cards.
  - When the whole batch fails, every sent card shows the error with Retry.
  - `HomeCard`: hidden renders nothing; loading has the spinner and `aria-busy`; an error has `role="alert"` and Retry; the title links when `to` is set.
  - `ScopeSwitch` is a labeled group of two buttons with `aria-pressed`, and saves `salescompel.homeScope`.
- [ ] **Step 2:** Run. Expected: FAIL.
- [ ] **Step 3:** Implement. Cards sit in a grid: three columns for figures, two for charts and lists, one below 800px.
- [ ] **Step 4:** Run. Expected: PASS. Commit "Add home page cards".

### Task 5: Sales home, addresses and menu entries

**Files:** Create `web/src/home/SalesHome.vue`, `web/src/home/cards/` (`TaskCard.vue`, `DealCard.vue`, `ForecastCard.vue`); modify `web/src/app/routes.ts`, `router.ts`, `navigation.ts`, `locales/messages/*.json`; test `web/test/navigation.test.ts`, `web/test/sales-home.test.ts`

**Interfaces:**
- Produces: navigation entries `salesHome`, `serviceHome`, `marketingHome`, `settingsHome`, first in their menus, labels `nav.salesHome` and so on; the three cards, reused by Tasks 6 and 7

- [ ] **Step 1: Failing tests**
  - `navigation.test.ts`: each menu starts with its home; `/sales` selects Sales, and so on; every entry shows without any object access; Service is still not empty.
  - `sales-home.test.ts`: with mock rows the page shows the three figures, both charts, the forecast with its quota, the deals and the tasks. A deal whose close date is before today reads "Overdue". A forecast without a quota has no quota line. Without Opportunity access only the tasks show; without Task as well, the page says there is nothing to show and names the menu.
- [ ] **Step 2:** Run. Expected: FAIL.
- [ ] **Step 3:** Implement. The title row has `ScopeSwitch` and Refresh. Figures link to `/o/Opportunity`, the forecast to `/forecasts`, deals and tasks to their records.
- [ ] **Step 4:** Run `npm test` and `npm run typecheck` in `web`. Expected: PASS. Commit "Add the Sales home page".

### Task 6: Marketing, Service and Settings homes

**Files:** Create `web/src/home/MarketingHome.vue`, `ServiceHome.vue`, `SettingsHome.vue`, `web/src/home/cards/RecentCard.vue`; modify `routes.ts`, `router.ts`, `locales/messages/*.json`; test `web/test/area-homes.test.ts`

- [ ] **Step 1: Failing tests**
  - Marketing: three figures, both charts, active campaigns with leads and responses, and the first five of `listEmailApi().list()`. A failing list email request leaves the other cards.
  - Service: recently viewed contacts and accounts from `recent?limit=200`, at most five each; tasks; New Contact and New Account only for objects the person can create. It has no text about cases.
  - Settings: the list of objects, for everyone; the four Setup links only when `setupAllowed`.
- [ ] **Step 2:** Run. Expected: FAIL.
- [ ] **Step 3:** Implement. `SettingsHome` takes over the object list and `app.homeHint` from `Home.vue`.
- [ ] **Step 4:** Run. Expected: PASS. Commit "Add the Marketing, Service and Settings home pages".

### Task 7: Home

**Files:** Modify `web/src/app/Home.vue`; modify the specs in `web/test/*.spec.ts` that use Home's object list; test `web/test/home.test.ts`

- [ ] **Step 1: Failing test** `home.test.ts`: three figures, won by month, leads by source, my tasks, `ItemsToApprove`, and recently viewed; no object list.
- [ ] **Step 2:** Run. Expected: FAIL.
- [ ] **Step 3:** Implement. In `form.spec.ts` and the other specs that click a list on Home, start at `/#/settings`.
- [ ] **Step 4:** Run `npm test`. Expected: PASS. Commit "Sum up sales, marketing and service on Home".

### Task 8: Browser checks and documents

**Files:** Modify `web/test/a11y.spec.ts`, `docs/ui-ux.md`, `CHANGELOG.md`, `docs/superpowers/specs/2026-11-04-salescompel-first-release-roadmap-design.md` (item 19), `README.md` screenshot if Home is shown; create `web/test/homes.spec.ts`

- [ ] **Step 1:** Add the five pages to `a11y.spec.ts`, with batch data that fills every card. `homes.spec.ts`: the scope survives a reload; a chart's tooltip shows on focus; one failed card shows Retry beside working ones; nothing overflows at 360px; right to left mirrors the columns.
- [ ] **Step 2:** Build and run both specs with the local Chromium. Expected: PASS. Look at a screenshot of each page in both themes and fix collisions and overflow.
- [ ] **Step 3:** Write "Home pages and charts" in `docs/ui-ux.md` (entry first in the menu, one color per chart, the table view, a hidden card is absent), and the changelog entry.
- [ ] **Step 4:** Run the lab check, web tests, `go vet ./...`, `gofmt -l .` and `sh scripts/check-file-size.sh`. Expected: all pass. Commit "Check and document the home pages", push and open the pull request with `Closes #257`.
