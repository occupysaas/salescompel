import test from "node:test";
import assert from "node:assert/strict";
import { existsSync } from "node:fs";
import {
  assessCoverage,
  requiredCoverage,
} from "../src/candidate-acceptance-contract.ts";

const ids = ["layouts/jsforce-seeded", "layouts/jsforce-profile-assignment"];

test("layouts are required OAuth acceptance proofs and cannot be omitted or skipped", () => {
  for (const id of ids) assert.ok(requiredCoverage.oauth.includes(id), id);
  const base = {
    schemaVersion: 1 as const,
    runId: "a".repeat(24),
    suite: "oauth" as const,
    complete: true,
    exitCode: 0,
    tests: requiredCoverage.oauth.map((id) => ({
      id,
      outcome: "passed" as const,
    })),
  };
  assert.equal(assessCoverage("oauth", base).outcome, "passed");
  for (const id of ids) {
    assert.equal(
      assessCoverage("oauth", {
        ...base,
        tests: base.tests.filter((t) => t.id !== id),
      }).outcome,
      "failed",
    );
    assert.equal(
      assessCoverage("oauth", {
        ...base,
        tests: base.tests.map((t) =>
          t.id === id ? { ...t, outcome: "skipped" as const } : t,
        ),
      }).outcome,
      "failed",
    );
  }
});

test("layout step definitions and response checks cover headings, identity and Contacts", async () => {
  const path = new URL("../src/candidate-layouts.ts", import.meta.url);
  assert.ok(
    existsSync(path),
    "candidate-layouts.ts must define the layout steps",
  );
  const { layoutSteps, assertLayout } = await import(path.href);
  assert.deepEqual(layoutSteps, ids);
  const layout = {
    id: "00h-seeded",
    detailLayoutSections: [
      { heading: "Account Information" },
      { heading: "Address Information" },
    ],
    editLayoutSections: [
      { heading: "Account Information" },
      { heading: "Address Information" },
    ],
    relatedLists: [{ name: "Contacts" }],
  };
  const expected = {
    id: layout.id,
    headings: ["Account Information", "Address Information"],
    contacts: true,
  };
  assert.doesNotThrow(() => assertLayout({ layouts: [layout] }, expected));
  for (const bad of [
    { layouts: [] },
    { layouts: [{ ...layout, id: "00h-wrong" }] },
    { layouts: [{ ...layout, detailLayoutSections: [] }] },
    { layouts: [{ ...layout, editLayoutSections: [] }] },
    { layouts: [{ ...layout, relatedLists: [] }] },
  ])
    assert.throws(() => assertLayout(bad, expected));
  assert.doesNotThrow(() =>
    assertLayout(
      {
        layouts: [
          {
            ...layout,
            id: "00h-test",
            detailLayoutSections: [{ heading: "Acceptance Information" }],
            editLayoutSections: [{ heading: "Acceptance Information" }],
          },
        ],
      },
      { id: "00h-test", headings: ["Acceptance Information"] },
    ),
  );
});

test("seeded layouts retain empty edit sections for the documented detail fallback", async () => {
  const { assertLayout } = await import("../src/candidate-layouts.ts");
  const layout = {
    id: "00h-seeded",
    detailLayoutSections: [{ heading: "Account Information" }],
    editLayoutSections: [],
    relatedLists: [],
  };
  const expected = {
    id: layout.id,
    headings: ["Account Information"],
    editHeadings: [],
  };
  assert.doesNotThrow(() => assertLayout({ layouts: [layout] }, expected));
  assert.throws(() =>
    assertLayout(
      {
        layouts: [
          { ...layout, editLayoutSections: [{ heading: "Unexpected" }] },
        ],
      },
      expected,
    ),
  );
});
