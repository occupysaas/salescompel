import assert from "node:assert/strict";
import test from "node:test";
import { readFile } from "node:fs/promises";
import { parse } from "yaml";
import { Ajv2020 } from "ajv/dist/2020.js";
import {
  loadCandidateOpenAPI,
  validateCandidateOpenAPI,
} from "../src/candidate-openapi-contract.ts";
import { ROOT } from "../src/versions.ts";

import { expected as earlier } from "./candidate-openapi-inventory.ts";
import {
  plan30Expected,
  plan30Sources,
} from "./candidate-openapi-inventory-plan30.ts";
import {
  plan32Expected,
  plan32Sources,
} from "./candidate-openapi-inventory-plan32.ts";
import {
  plan51Expected,
  plan51Sources,
} from "./candidate-openapi-inventory-plan51.ts";
import {
  plan62Expected,
  plan62Sources,
} from "./candidate-openapi-inventory-plan62.ts";
import {
  plan63Expected,
  plan63Sources,
} from "./candidate-openapi-inventory-plan63.ts";
import {
  plan64Expected,
  plan64Sources,
} from "./candidate-openapi-inventory-plan64.ts";
import {
  plan66Expected,
  plan66Sources,
} from "./candidate-openapi-inventory-plan66.ts";
import {
  plan71Expected,
  plan71Sources,
} from "./candidate-openapi-inventory-plan71.ts";
import {
  setupExpected,
  setupSources,
} from "./candidate-openapi-inventory-setup.ts";
import {
  plan45Expected,
  plan45Sources,
} from "./candidate-openapi-inventory-plan45.ts";
import { plan79Expected } from "./candidate-openapi-inventory-plan79.ts";
import {
  plan80Expected,
  plan80Sources,
} from "./candidate-openapi-inventory-plan80.ts";
import {
  plan99Expected,
  plan99Sources,
} from "./candidate-openapi-inventory-plan99.ts";
import { plan101Expected } from "./candidate-openapi-inventory-plan101.ts";
import { plan91Expected } from "./candidate-openapi-inventory-plan91.ts";
const expected = [
  ...earlier,
  ...plan30Expected,
  ...plan32Expected,
  ...plan45Expected,
  ...plan51Expected,
  ...plan62Expected,
  ...plan63Expected,
  ...plan64Expected,
  ["/services/data/v65.0/actions/custom", "get", "candidateActionsCustom"],
  ["/services/data/v65.0/actions/custom/flow", "get", "candidateFlowActions"],
  [
    "/services/data/v65.0/actions/custom/flow/{name}",
    "get",
    "candidateDescribeFlowAction",
  ],
  [
    "/services/data/v65.0/actions/custom/flow/{name}",
    "post",
    "candidateInvokeFlowAction",
  ],
  ...plan66Expected,
  ...plan71Expected,
  ...plan79Expected,
  ...plan80Expected,
  ...plan99Expected,
  ...plan101Expected,
  ...plan91Expected,
  ...setupExpected,
  [
    "/services/data/v65.0/composite/tree/{sObject}",
    "post",
    "candidateCompositeTree",
  ],
];

const doc = async (): Promise<Record<string, any>> =>
  loadCandidateOpenAPI() as Promise<Record<string, any>>;
const urls = async () =>
  new Set<string>(
    parse(
      await readFile(ROOT + "/docs/compat/sources.yaml", "utf8"),
    ).sources.flatMap((s: { id: string; url: string }) => [s.id, s.url]),
  );

test("candidateContractInventory", async () => {
  const d = await doc();
  assert.equal(d.openapi, "3.2.1");
  assert.deepEqual(d.servers, [{ url: "/" }]);
  const actual = Object.entries(d.paths).flatMap(([path, p]) =>
    Object.entries(p as Record<string, Record<string, unknown>>)
      .filter(([method]) =>
        ["get", "post", "put", "patch", "delete"].includes(method),
      )
      .map(([method, op]) => [path, method, op.operationId]),
  );
  assert.deepEqual(actual.sort(), structuredClone(expected).sort());
  assert.deepEqual(d.security, [{ bearerAuth: [] }]);
  for (const mutate of [
    (x: Record<string, any>) =>
      (x.paths["/services/data/v65.0/composite/batch"] = {
        post: x.paths["/services/data/v65.0/sobjects/Account"].post,
      }),
    (x: Record<string, any>) => {
      x.paths["/services/data/v{version}"] = x.paths["/services/data"];
      delete x.paths["/services/data"];
    },
    (x: Record<string, any>) =>
      (x.servers = [{ url: "https://PRIVATE_MARKER.invalid" }]),
    (x: Record<string, any>) => (x.security = []),
    (x: Record<string, any>) =>
      (x.paths["/services/data"].get.responses.default = {
        description: "anything",
      }),
    (x: Record<string, any>) => {
      x.paths["/services/data"].get.responses["201"] =
        x.paths["/services/data"].get.responses["200"];
      delete x.paths["/services/data"].get.responses["200"];
    },
  ]) {
    const x = structuredClone(d);
    mutate(x);
    await assert.rejects(
      validateCandidateOpenAPI(x, await urls()),
      /^Error: candidate-openapi-/,
    );
  }
});
test("candidateContractProvenance", async () => {
  const d = await doc();
  const registered = await urls();
  const missingTreeSource = new Set(registered);
  missingTreeSource.delete("t3");
  await assert.rejects(
    validateCandidateOpenAPI(d, missingTreeSource),
    /^Error: candidate-openapi-/,
  );
  for (const [path, method] of expected) {
    if (path === "/services/data/v65.0/composite/tree/{sObject}") {
      assert.deepEqual(d.paths[path][method]["x-source"], [
        "t1",
        "t2",
        "t3",
        "t4",
        "t5",
      ]);
      for (const key of d.paths[path][method]["x-source"])
        assert.ok(registered.has(key));
      continue;
    }
    if (d.paths[path]["x-candidate-extension"]) {
      assert.equal(d.paths[path]["x-candidate-extension"], true);
      continue;
    }
    if (path === "/services/data/v65.0/graphql") {
      assert.equal(d.paths[path][method]["x-source"], "candidate");
      continue;
    }
    if (
      /^\/services\/data\/v65\.0\/sobjects\/Quote(?:LineItem)?(?:\/describe|\/\{recordId\})?$/.test(
        path,
      )
    ) {
      assert.equal(d.paths[path][method]["x-source"], "documented");
      continue;
    }
    if (
      /^\/services\/data\/v65\.0\/sobjects\/(?:Task|Event|Note)(?:\/describe|\/\{recordId\})?$/.test(
        path,
      )
    ) {
      assert.equal(
        d.paths[path][method]["x-source"],
        "docs/compat/plan-40-activities-notes.md",
      );
      continue;
    }
    if (
      /^\/services\/data\/v65\.0\/(?:sobjects\/EmailMessage(?:Relation)?(?:\/describe|\/\{recordId\})?|actions(?:\/standard(?:\/emailSimple)?)?|candidate\/email\/settings)$/.test(
        path,
      )
    ) {
      assert.equal(
        d.paths[path][method]["x-source"],
        "docs/compat/plan-52-activity-email.md",
      );
      continue;
    }
    if (
      /^\/services\/data\/v65\.0\/sobjects\/Campaign(?:Member(?:Status)?)?(?:\/describe|\/\{recordId\})?$/.test(
        path,
      )
    ) {
      assert.equal(d.paths[path][method]["x-source"], "observed");
      continue;
    }
    const planSource =
      plan45Sources[path] ??
      plan32Sources[path] ??
      plan62Sources[path] ??
      plan63Sources[path] ??
      plan64Sources[path];
    if (planSource) {
      assert.equal(d.paths[path][method]["x-source"], planSource);
      continue;
    }
    if (path.startsWith("/services/data/v65.0/actions/custom")) {
      assert.equal(
        d.paths[path][method]["x-source"],
        "docs/compat/plan-67-flow-runtime.md",
      );
      continue;
    }
    if (plan66Sources[path]) {
      assert.equal(d.paths[path][method]["x-source"], plan66Sources[path]);
      continue;
    }
    if (plan71Sources[path]) {
      assert.equal(d.paths[path][method]["x-source"], plan71Sources[path]);
      continue;
    }
    const setupSource =
      setupSources[path] ?? plan80Sources[path] ?? plan99Sources[path];
    if (setupSource) {
      assert.equal(d.paths[path][method]["x-source"], setupSource);
      continue;
    }
    if (plan51Sources[path]) {
      assert.equal(d.paths[path][method]["x-source"], plan51Sources[path]);
      continue;
    }
    if (plan30Sources[path]) {
      assert.equal(d.paths[path][method]["x-source"], plan30Sources[path]);
      continue;
    }
    if (path === "/services/Soap/m/65.0") {
      assert.equal(d.paths[path][method]["x-source"], "documented");
      continue;
    }
    if (path.startsWith("/services/data/v65.0/metadata/deployRequest")) {
      assert.equal(d.paths[path][method]["x-source"], "observed");
      continue;
    }
    if (path.includes("/describe/layouts")) {
      assert.equal(d.paths[path][method]["x-source"], "documented");
      continue;
    }
    if (
      /^\/services\/data\/v65\.0\/candidate\/(?:analytics\/permissions|leads\/(?:permissions|\{id\}\/convert)|sobjects\/\{object\}\/listviews(?:\/\{id\}(?:\/soql)?)?|reports(?:\/(?:fields|run|\{id\}(?:\/run)?))?|dashboards(?:\/\{id\}(?:\/run)?)?)$/.test(
        path,
      )
    ) {
      assert.equal(d.paths[path][method]["x-source"], "candidate");
      continue;
    }
    assert.ok(d.paths[path][method]["x-source"].length);
    for (const u of d.paths[path][method]["x-source"])
      assert.ok(registered.has(u));
  }
  for (const mutate of [
    (x: Record<string, any>) =>
      delete x.paths["/services/data"].get["x-source"],
    (x: Record<string, any>) =>
      (x.paths["/services/data"].get["x-source"] = [
        "https://PRIVATE_MARKER.invalid",
      ]),
    (x: Record<string, any>) => (x.components.schemas.AccountRead = {}),
    (x: Record<string, any>) =>
      (x.components.schemas.AccountRead = {
        $ref: "https://PRIVATE_MARKER.invalid",
      }),
  ]) {
    const x = structuredClone(d);
    mutate(x);
    await assert.rejects(
      validateCandidateOpenAPI(x, registered),
      /^Error: candidate-openapi-/,
    );
  }
});
test("candidateContractShapes", async () => {
  const d = await doc();
  const definitions = JSON.parse(
    JSON.stringify(d.components.schemas).replaceAll(
      "#/components/schemas/",
      "#/$defs/",
    ),
  );
  const check = (name: string, data: unknown) =>
    new Ajv2020({ strict: true, keywords: ["x-source"] }).compile({
      $defs: definitions,
      $ref: "#/$defs/" + name,
    })(data);
  const describe =
    d.paths["/services/data/v65.0/actions/custom/flow/{name}"].get;
  assert.deepEqual(
    describe.responses["400"].content["application/json"].schema,
    {
      $ref: "#/components/schemas/Errors",
    },
  );
  assert.ok(check("FlowActionRequest", { inputs: Array(2001).fill({}) }));
  const person = { RecordTypeId: "012000000000001", LastName: "Lane" };
  for (const [schema, good, bad] of [
    [
      "FlowActionRequest",
      { inputs: [{ count: 2, flag: true }] },
      { inputs: [null] },
    ],
    [
      "FlowActionFinishedOutputs",
      {
        Flow__InterviewStatus: "Finished",
        Flow__InterviewGuid: "example",
        total: null,
      },
      { Flow__InterviewStatus: "Finished" },
    ],
    [
      "FlowActionFailedOutputs",
      { Flow__InterviewStatus: "Error" },
      { Flow__InterviewStatus: "Error", total: 0 },
    ],
    [
      "CompositeTreeRequest",
      {
        records: [
          {
            attributes: { type: "Account", referenceId: "a" },
            Contacts: {
              records: [{ attributes: { type: "Contact", referenceId: "c" } }],
            },
          },
        ],
      },
      {
        records: [
          {
            attributes: { type: "Account", referenceId: "a" },
            Contacts: { records: [{ attributes: { type: "Contact" } }] },
          },
        ],
      },
    ],
    [
      "CompositeTreeRequest",
      { records: [] },
      { records: [{ attributes: { referenceId: "a" } }] },
    ],
    [
      "CompositeTreeFailure",
      {
        hasErrors: true,
        results: [
          {
            referenceId: "a",
            errors: [
              {
                statusCode: "INVALID_FIELD",
                message: "Unknown field",
                fields: [],
              },
            ],
          },
        ],
      },
      {
        hasErrors: true,
        results: [
          {
            referenceId: "a",
            errors: [{ statusCode: "INVALID_FIELD", message: "Unknown field" }],
          },
        ],
      },
    ],
    ["AccountCreate", { Name: "A", Compat_Text__c: null }, {}],
    ["AccountCreate", person, { RecordTypeId: person.RecordTypeId }],
    ["AccountCreate", { LastName: "Lane" }, {}],
    [
      "ContactCreate",
      { LastName: "Contact", AccountId: null },
      { FirstName: "only" },
    ],
    ["AccountPatch", { PersonEmail: null }, { PersonContactId: null }],
    ["ContactPatch", {}, { IsPersonAccount: true }],
    ["AccountPatch", { Compat_Key__c: null }, { Id: "readonly" }],
    ["ContactPatch", {}, { Unknown: "field" }],
    [
      "AccountUpsert",
      { Name: "A", Compat_Key__c: null },
      { Compat_Key__c: "path-only" },
    ],
    [
      "AccountProjection",
      { attributes: { type: "Account" }, Name: "A" },
      { attributes: { type: "Account" }, Unknown: "field" },
    ],
    [
      "ContactProjection",
      { attributes: { type: "Contact" }, Account: null },
      { attributes: { type: "Contact" }, Account: 7 },
    ],
    [
      "AccountRead",
      {
        attributes: { type: "Account" },
        Id: "id",
        Name: "A",
        Compat_Key__c: null,
      },
      { attributes: { type: "Account" }, Name: "A" },
    ],
  ] as const) {
    assert.equal(check(schema, good), true, schema);
    assert.equal(check(schema, bad), false, schema);
  }
  assert.equal(
    check("AccountCreate", {
      Name: "a".repeat(255),
      Compat_Text__c: "x".repeat(80),
    }),
    true,
  );
  assert.equal(check("AccountCreate", { Name: "a".repeat(256) }), false);
  assert.equal(
    check("AccountCreate", { Name: "A", Compat_Key__c: "x".repeat(81) }),
    false,
  );
  assert.equal(check("AccountCreate", { Name: 3 }), false);
  assert.equal(
    check("Resources", {
      sobjects: "/services/data/v65.0/sobjects",
      query: "/services/data/v65.0/query",
      recent: "/services/data/v65.0/recent",
      search: "/services/data/v65.0/search",
      parameterizedSearch: "/services/data/v65.0/parameterizedSearch",
      openapi: "/services/data/v65.0/openapi.yaml",
      actions: "/services/data/v65.0/actions",
      composite: "/services/data/v65.0/composite",
      process: "/services/data/v65.0/process",
      graphql: "/services/data/v65.0/graphql",
    }),
    true,
  );
  assert.equal(
    d.paths["/services/data/v65.0/sobjects/Account/{recordId}"].patch.responses[
      "204"
    ].content,
    undefined,
  );
});
test("candidate foundation ID forms and record errors are documented", async () => {
  const d = await doc();
  for (const object of ["Account", "Contact"]) {
    const path = d.paths[`/services/data/v65.0/sobjects/${object}/{recordId}`];
    for (const method of ["get", "patch", "delete"]) {
      const parameter = path[method].parameters.find(
        (p: { name: string; description: string }) => p.name === "recordId",
      );
      assert.match(parameter.description, /15-character/);
      assert.match(parameter.description, /18-character/);
      assert.match(parameter.description, /case-sensitive/);
      assert.equal(
        path[method].responses["404"].$ref,
        "#/components/responses/Error",
      );
    }
    assert.equal(
      d.paths[`/services/data/v65.0/sobjects/${object}/describe`].get.responses[
        "404"
      ].$ref,
      "#/components/responses/Error",
    );
  }
  const upsert =
    d.paths["/services/data/v65.0/sobjects/Account/Compat_Key__c/{externalId}"]
      .patch;
  assert.match(upsert.parameters[0].description, /ASCII spaces/);
  assert.match(upsert.parameters[0].description, /NFC/);
  assert.match(upsert.parameters[0].description, /full case folding/);
  assert.equal(d.components.schemas.Error.additionalProperties, false);
});
