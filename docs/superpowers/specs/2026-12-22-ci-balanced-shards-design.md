# Balanced CI shards — short design

Status: approved by the maintainer, 2026-12-22.

## Intent

The roadmap is about half done and the suite will keep growing. Bring the slow
CI jobs down to about 15 minutes now, so there is room to grow. 15 minutes is
a starting point, not a limit: nothing fails or opens an issue above it.

## Observed

Nightly run 51089345017 and pull request run 51124048260, 2026-12-22:

- `database` took 37–54 minutes: one serial job.
- `platform-1` to `platform-4` took 20–37 minutes. The name hash is uneven: 18
  to 30 minutes of tests in the same nightly.
- `api` took 30–37 minutes, of which 16–19 were the test step. Installing
  Chromium took 9 and 20 minutes.
- The organization's plan runs 20 jobs at once. A full pull request uses
  about 12, so shards alone would make pull requests queue.
- Go tests run one at a time. A local profile used about 75% of one core.
- `metadata.LoadSnapshot` runs one field query per object. In a six-test
  local sample that was about a quarter of all statements.
- Turning PostgreSQL durability off saved under 10% locally. Not pursued.

## Design

1. **Balanced Go shards.** `database` and `platform-*` become `go-1` to
   `go-N`. A checked-in timings file gives each top-level test a weight. A
   test missing from it is placed by a hash of its name, so new tests need
   no entry. Tests are packed by weight, aiming for 10 to 15 minutes of
   testing a job, and N follows from the total. Refreshing the file corrects
   for each runner's speed, because runners differ by a factor of two. Every listed test belongs to exactly one shard and
   must report a result. Each job runs two test processes, each with its own
   database.
2. **api in two.** Two groups, each with its own server and database. The
   restart checks stay with the OAuth and schema state they verify. Every
   group needs Chromium, because preflight launches it and the combined
   report compares its version. apt, the slow part, runs only if the launch
   fails. Later pushes to a pull request take the browser from a cache. The
   nightly run uses no caches.
3. **Catalog load.** `LoadSnapshot` reads all fields in one query, with the
   same result and errors.
4. **Open plans.** AGENTS.md gains guidance on keeping tests fast, and each
   open brief gains a "Keeping tests fast" section specific to its work.
5. **Visibility.** The full run's summary lists job times and slowest tests.

## Constraints

- No test, required coverage or `-race` run is dropped.
- `gate` stays the required check. Selection by affected package still works.
- No wall-clock limit fails a test or a pull request (AGENTS.md).
- Two test processes on one runner are kept only if CI shows them reliable.

## Approaches

- **Weighted shards with two processes a job (chosen).** Balanced, grows with
  the suite and stays within the job limit.
- **More hash shards.** Smallest change, but uneven and reaches the limit.
- **Split `internal/platform` into packages.** Also reduces what a change
  selects, but conflicts with every open pull request. Later work (G49-01).

## Delivery

Three pull requests: items 1, 2 and 5, then item 3, then item 4.

## Left to the builder

The timings file's format and refresh command, how groups are named in
reports, and which client flows go in each api group.
