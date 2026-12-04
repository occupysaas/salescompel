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

for (const orphan of [
  "none",
  "OpportunityHistory",
  "OpportunityContactRole",
  "OpportunityLineItem",
  "PricebookEntry",
  "failed-query",
])
  test(`opportunity cleanup orders dependencies and checks cascades: ${orphan}`, async () => {
    const dir = await mkdtemp(join(tmpdir(), "p38-fixtures-"));
    const path = join(dir, "journal");
    try {
      await writeFile(path, "", { mode: 0o600 });
      const c = { fixtureJournal: path, runId: "a".repeat(24) } as GateContext;
      const objects = [
        "Account",
        "Fixture__c",
        "Product2",
        "Pricebook2",
        "Contact",
        "Opportunity",
      ];
      const ids = objects.map((_, i) => `${i}`.repeat(18));
      for (const [i, object] of objects.entries()) {
        const e: FixtureEvent = {
          schemaVersion: 1,
          runId: c.runId,
          operationId: object,
          principal: "admin",
          object,
          names: [object],
          kind: "intent",
        };
        await recordFixtureEvent(path, e);
        await recordFixtureEvent(path, { ...e, kind: "known", id: ids[i] });
      }
      const deleted = new Set<string>(),
        order: string[] = [],
        queries: string[] = [];
      const result = await cleanupFixtures(
        c,
        async (_c, _role, url, method) => {
          if (url.includes("/query?")) {
            const q = decodeURIComponent(url.split("q=")[1]);
            queries.push(q);
            const parent = /WHERE (Opportunity|Product2|Pricebook2)Id = /.exec(
              q,
            )?.[1];
            assert.ok(parent && q.includes(ids[objects.indexOf(parent)]));
            assert.ok(
              deleted.has(parent),
              "child checks follow parent deletion",
            );
            if (orphan === "failed-query") return { status: 500, body: null };
            const remains = q.includes(`FROM ${orphan} `);
            return {
              status: 200,
              body: {
                totalSize: remains ? 1 : 0,
                records: remains ? [{ Id: "orphan" }] : [],
                done: true,
              },
            };
          }
          const object = url.split("/").at(-2)!;
          if (method === "DELETE") {
            order.push(object);
            deleted.add(object);
            return { status: 204, body: null };
          }
          return deleted.has(object)
            ? { status: 404, body: null }
            : { status: 200, body: { Name: object, LastName: object } };
        },
      );
      assert.deepEqual(order, [
        "Opportunity",
        "Contact",
        "Account",
        "Fixture__c",
        "Product2",
        "Pricebook2",
      ]);
      assert.equal(queries.length, 5);
      assert.equal(result.verified, orphan === "none");
    } finally {
      await rm(dir, { recursive: true, force: true });
    }
  });
