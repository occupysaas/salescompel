import test from "node:test";
import assert from "node:assert/strict";
import { mkdtemp, writeFile, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import {
  cleanupFixtures,
  recordFixtureEvent,
  type FixtureEvent,
} from "../src/candidate-acceptance-fixtures.ts";
import type { GateContext } from "../src/candidate-acceptance-preflight.ts";

test("journal cleans up list views through candidate DELETE and verifies public absence", async () => {
  const dir = await mkdtemp(join(tmpdir(), "p42-fixtures-"));
  try {
    const path = join(dir, "journal");
    await writeFile(path, "", { mode: 0o600 });
    const event: FixtureEvent = {
      schemaVersion: 1,
      runId: "a".repeat(24),
      operationId: "view",
      principal: "admin",
      object: "Account",
      resource: "listview",
      names: ["Search view"],
      kind: "intent",
    };
    await recordFixtureEvent(path, event);
    await recordFixtureEvent(path, {
      ...event,
      kind: "known",
      id: "00B000000000001AAA",
    });
    let deleted = false;
    const calls: string[] = [];
    const result = await cleanupFixtures(
      { fixtureJournal: path, runId: event.runId } as GateContext,
      async (_c, _role, url, method = "GET") => {
        calls.push(`${method} ${url}`);
        if (method === "DELETE") {
          deleted = true;
          return { status: 204, body: null };
        }
        return deleted
          ? { status: 404, body: null }
          : { status: 200, body: { label: "Search view" } };
      },
    );
    assert.equal(result.verified, true);
    assert.deepEqual(calls, [
      "GET /services/data/v65.0/sobjects/Account/listviews/00B000000000001AAA",
      "DELETE /services/data/v65.0/candidate/sobjects/Account/listviews/00B000000000001AAA",
      "GET /services/data/v65.0/sobjects/Account/listviews/00B000000000001AAA",
    ]);
  } finally {
    await rm(dir, { recursive: true, force: true });
  }
});
