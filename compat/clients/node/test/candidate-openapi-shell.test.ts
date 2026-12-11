import test from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { parse } from "yaml";
import { ROOT } from "../src/versions.ts";
import { validateCandidateOpenAPI } from "../src/candidate-openapi-contract.ts";
import { createCandidateTrafficValidator } from "../src/candidate-openapi-traffic.ts";

async function fixture() {
  const d = parse(await readFile(ROOT + "api/candidate-openapi.yaml", "utf8"));
  const registry = parse(
    await readFile(ROOT + "docs/compat/sources.yaml", "utf8"),
  );
  return {
    d,
    urls: new Set<string>(
      registry.sources.flatMap((s: { id: string; url: string }) => [
        s.url,
        s.id,
      ]),
    ),
  };
}

test("shell contract accepts documented layouts and bounded session extensions", async () => {
  const { d, urls } = await fixture();
  await validateCandidateOpenAPI(d, urls);
  const validator = await createCandidateTrafficValidator(d);
  assert.deepEqual(
    validator.validate({
      method: "GET",
      path: "/services/data/v65.0/sobjects/Account/describe/layouts",
      request: { contentType: null },
      response: {
        status: 200,
        contentType: "application/json",
        body: Buffer.from(
          JSON.stringify({
            layouts: [
              {
                id: "00h-seed",
                detailLayoutSections: [],
                editLayoutSections: [],
                relatedLists: [],
              },
            ],
            recordTypeMappings: [
              {
                recordTypeId: "012000000000000AAA",
                layoutId: "00h-seed",
                name: "Master",
                available: true,
                defaultRecordTypeMapping: true,
                master: true,
              },
            ],
            recordTypeSelectorRequired: false,
          }),
        ),
      },
    }),
    {
      operationId: "candidateDescribeLayouts",
      requestIssues: [],
      responseIssues: [],
    },
  );
  // Cookie sessions are first-party extensions outside the compatibility
  // traffic model, which deliberately carries no cookie or header values.
  assert.deepEqual(
    validator.validate({
      method: "POST",
      path: "/candidate/session/token",
      request: { contentType: null },
      response: {
        status: 401,
        contentType: "application/json",
        body: Buffer.from('{"error":"no_session"}'),
      },
    }).requestIssues,
    ["route"],
  );
});

test("extension markers cannot hide compatibility operations or arbitrary routes", async () => {
  const { d, urls } = await fixture();
  for (const mutate of [
    (x: typeof d) => {
      x.paths["/services/data"]["x-candidate-extension"] = true;
    },
    (x: typeof d) => {
      x.paths["/candidate/unknown"] = x.paths["/candidate/session/token"];
    },
    (x: typeof d) => {
      delete x.paths["/candidate/session/token"]["x-candidate-extension"];
    },
    (x: typeof d) => {
      x.paths["/candidate/session/token"].post.security = [];
    },
    (x: typeof d) => {
      x.paths["/candidate/session/token"].get =
        x.paths["/candidate/session/token"].post;
    },
  ]) {
    const x = structuredClone(d);
    mutate(x);
    await assert.rejects(validateCandidateOpenAPI(x, urls));
    await assert.rejects(createCandidateTrafficValidator(x));
  }
  d.paths["/services/data"].get["x-source"] = "documented";
  await assert.rejects(validateCandidateOpenAPI(d, urls));
});
