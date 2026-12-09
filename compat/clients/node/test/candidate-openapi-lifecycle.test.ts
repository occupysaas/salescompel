import assert from "node:assert/strict";
import test from "node:test";
import { loadCandidateOpenAPI } from "../src/candidate-openapi-contract.ts";
import { createCandidateTrafficValidator } from "../src/candidate-openapi-traffic.ts";
import type { CandidateExchange } from "../src/candidate-openapi-model.ts";

const base = "/services/data/v65.0";
const id = "001000000000001AAA";
const json = (
  path: string,
  body: unknown,
  status = 200,
  method = "GET",
  request: CandidateExchange["request"] = { contentType: null },
): CandidateExchange => ({
  method,
  path,
  request,
  response: {
    status,
    contentType: "application/json",
    body: Buffer.from(JSON.stringify(body)),
  },
});

test("lifecycle traffic matches its operations", async () => {
  const v = createCandidateTrafficValidator(await loadCandidateOpenAPI());
  const validate = async (e: CandidateExchange) => (await v).validate(e);
  const range = "?start=2026-12-07T00:00:00Z&end=2026-12-09T00:00:00Z";
  const cases: [CandidateExchange, string][] = [
    [
      json(base + "/queryAll?q=SELECT+Id+FROM+Account", {
        done: true,
        totalSize: 0,
        records: [],
      }),
      "candidateQueryAll",
    ],
    [
      json(base + "/sobjects/Account/updated" + range, {
        ids: [id],
        latestDateCovered: "2026-12-08T22:56:00.000+0000",
      }),
      "candidateUpdated",
    ],
    [
      json(base + "/sobjects/Account/deleted" + range, {
        deletedRecords: [{ id, deletedDate: "2026-12-08T22:56:28.000+0000" }],
        earliestDateAvailable: "2026-11-20T10:15:00.000+0000",
        latestDateCovered: "2026-12-08T22:56:00.000+0000",
      }),
      "candidateDeleted",
    ],
    [
      json(base + "/limits", {
        DailyApiRequests: { Max: 15000, Remaining: 14999 },
        PermissionSets: {
          Max: 1500,
          Remaining: 1498,
          CreateCustom: { Max: 12, Remaining: 10 },
        },
      }),
      "candidateLimits",
    ],
    [
      json(base + "/candidate/recyclebin", { records: [], next: null }),
      "candidateRecycleBinList",
    ],
    [
      json(
        base + "/candidate/recyclebin/undelete",
        { results: [{ id, success: true, errors: [] }] },
        200,
        "POST",
        {
          contentType: "application/json",
          body: Buffer.from(JSON.stringify({ ids: [id] })),
        },
      ),
      "candidateRecycleBinUndelete",
    ],
  ];
  for (const [e, operation] of cases) {
    const r = await validate(e);
    assert.equal(r.operationId, operation);
    assert.deepEqual([r.requestIssues, r.responseIssues], [[], []]);
  }
  // Conditional answers: 304 has no body; 412 is the error array.
  const notModified = json(base + "/sobjects/Account/" + id, "", 304);
  notModified.response = {
    status: 304,
    contentType: null,
    body: Buffer.alloc(0),
  };
  const r304 = await validate(notModified);
  assert.deepEqual([r304.requestIssues, r304.responseIssues], [[], []]);
  const failed = json(
    base + "/sobjects/Account/" + id,
    [
      {
        message: "entity failed If-Match test on update",
        errorCode: "MATCH_PRECONDITION_FAILED",
        fields: [],
      },
    ],
    412,
    "PATCH",
    {
      contentType: "application/json",
      body: Buffer.from(JSON.stringify({ Name: "new" })),
    },
  );
  const r412 = await validate(failed);
  assert.deepEqual([r412.requestIssues, r412.responseIssues], [[], []]);
});
