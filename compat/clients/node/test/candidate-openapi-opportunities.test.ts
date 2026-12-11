import test from "node:test";
import assert from "node:assert/strict";
import { Ajv2020 } from "ajv/dist/2020.js";
import {
  loadCandidateOpenAPI,
  validateCandidateOpenAPI,
} from "../src/candidate-openapi-contract.ts";
import { readFile } from "node:fs/promises";
import { parse } from "yaml";
import { ROOT } from "../src/versions.ts";

const base = "/services/data/v65.0/sobjects/";
const objects = [
  "Opportunity",
  "OpportunityContactRole",
  "OpportunityShare",
  "OpportunityHistory",
  "OpportunityStage",
];

test("Plan 38 declares exactly its supported standard object operations", async () => {
  const d = (await loadCandidateOpenAPI()) as Record<string, any>;
  const actual = Object.entries(d.paths)
    .filter(([p]) =>
      objects.some((o) => p === base + o || p.startsWith(base + o + "/")),
    )
    .flatMap(([p, item]) =>
      Object.entries(item as Record<string, any>).map(([m, op]) => [
        p,
        m,
        op.operationId,
      ]),
    )
    .sort();
  const expected = objects
    .flatMap((o) => [
      [base + o + "/describe", "get", "candidateDescribe" + o],
      [base + o + "/{recordId}", "get", "candidateRead" + o],
      ...([
        "Opportunity",
        "OpportunityContactRole",
        "OpportunityShare",
      ].includes(o)
        ? [
            [base + o, "post", "candidateCreate" + o],
            [base + o + "/{recordId}", "patch", "candidateUpdate" + o],
            [base + o + "/{recordId}", "delete", "candidateDelete" + o],
          ]
        : []),
    ])
    .sort();
  assert.equal(actual.length, 19);
  assert.deepEqual(actual, expected);
  const registry = parse(
    await readFile(ROOT + "/docs/compat/sources.yaml", "utf8"),
  );
  const urls = new Set<string>(
    registry.sources.flatMap((s: { id: string; url: string }) => [s.url, s.id]),
  );
  // New objects do not exempt inventory or provenance enforcement.
  for (const mutate of [
    (x: Record<string, any>) => {
      delete x.paths[base + "Opportunity/describe"];
    },
    (x: Record<string, any>) => {
      x.paths[base + "Opportunity/describe"].get["x-source"] = [
        "https://unregistered.invalid/",
      ];
    },
    (x: Record<string, any>) => {
      x.paths[base + "OpportunityHistory"] = {
        post: structuredClone(x.paths[base + "Opportunity"].post),
      };
    },
  ]) {
    const changed = structuredClone(d);
    mutate(changed);
    await assert.rejects(validateCandidateOpenAPI(changed, urls));
  }
});

test("operator sharing rule schema is closed and bounds opportunity access", async () => {
  const d = (await loadCandidateOpenAPI()) as Record<string, any>;
  const rule = d.components.schemas.SharingRule;
  assert.equal(rule.additionalProperties, false);
  const validate = new Ajv2020({ strict: true }).compile(rule);
  assert.equal(
    validate({ Object: "Account", Access: "Read", OpportunityAccess: "Read" }),
    true,
  );
  assert.equal(validate({ Object: "Account", Access: "Read" }), true);
  assert.equal(
    validate({ Object: "Account", OpportunityAccess: "All" }),
    false,
  );
  assert.equal(validate({ Object: "Account", Unexpected: "value" }), false);
});

test("Plan 38 compiles in the bounded traffic validator and validates opportunity creates", async () => {
  const { createCandidateTrafficValidator } =
    await import("../src/candidate-openapi-traffic.ts");
  const v = await createCandidateTrafficValidator(await loadCandidateOpenAPI());
  const body = {
    Name: "Contract",
    StageName: "Qualify",
    CloseDate: "2026-12-31",
  };
  const validate = (fields: Record<string, unknown>) =>
    v.validate({
      method: "POST",
      path: base + "Opportunity",
      request: {
        contentType: "application/json",
        body: Buffer.from(JSON.stringify(fields)),
      },
      response: {
        status: 201,
        contentType: "application/json",
        body: Buffer.from(
          JSON.stringify({
            id: "006000000000001AAA",
            success: true,
            errors: [],
          }),
        ),
      },
    });
  for (const StageName of ["No Such Stage", "Prospecting"])
    assert.deepEqual(validate({ ...body, StageName }).requestIssues, []);
  const valid = validate(body);
  assert.deepEqual([valid.requestIssues, valid.responseIssues], [[], []]);
  for (const bad of [
    { ...body, CloseDate: "not-a-date" },
    { ...body, StageName: 12 },
    { ...body, Unexpected: true },
  ])
    assert.deepEqual(validate(bad).requestIssues, ["request-schema"]);
});

test("history schemas accept the server's compact-offset datetime wire format", async () => {
  const d = (await loadCandidateOpenAPI()) as Record<string, any>;
  const definitions = JSON.parse(
    JSON.stringify(d.components.schemas).replaceAll(
      "#/components/schemas/",
      "#/$defs/",
    ),
  );
  for (const name of [
    "OpportunityHistoryRead",
    "OpportunityHistoryProjection",
  ]) {
    const validate = new Ajv2020({ strict: true }).compile({
      $defs: definitions,
      $ref: "#/$defs/" + name,
    });
    const history = {
      attributes: { type: "OpportunityHistory" },
      OpportunityId: "006000000000001AAA",
      StageName: "Qualify",
      CloseDate: "2026-12-31",
      CreatedDate: "2026-12-02T14:00:00.000+0000",
    };
    for (const CreatedDate of [
      history.CreatedDate,
      "2026-12-02T14:00:00.000Z",
      "2026-12-02T14:00:00.000+00:00",
      "2026-12-02T14:00:00.000-0500",
    ])
      assert.equal(
        validate({ ...history, CreatedDate }),
        true,
        `${name}: ${CreatedDate}`,
      );
    for (const CreatedDate of [
      "not-a-date",
      "2026-12-02T14:00:00.000+00",
      "2026-12-02T14:00:00.000",
    ])
      assert.equal(
        validate({ ...history, CreatedDate }),
        false,
        `${name}: ${CreatedDate}`,
      );
  }
});

test("stage schemas preserve observed inactive null probability and order", async () => {
  const d = (await loadCandidateOpenAPI()) as Record<string, any>;
  const definitions = JSON.parse(
    JSON.stringify(d.components.schemas).replaceAll(
      "#/components/schemas/",
      "#/$defs/",
    ),
  );
  for (const name of ["OpportunityStageRead", "OpportunityStageProjection"]) {
    const validate = new Ajv2020({ strict: true }).compile({
      $defs: definitions,
      $ref: "#/$defs/" + name,
    });
    assert.equal(
      validate({
        attributes: { type: "OpportunityStage" },
        ApiName: "Prospecting",
        IsActive: false,
        SortOrder: null,
        DefaultProbability: null,
      }),
      true,
      name,
    );
  }
});
