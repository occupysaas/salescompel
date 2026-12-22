import assert from "node:assert/strict";
import test from "node:test";
import { loadCandidateOpenAPI } from "../src/candidate-openapi-contract.ts";
import { createCandidateTrafficValidator } from "../src/candidate-openapi-traffic.ts";
import type { CandidateExchange } from "../src/candidate-openapi-model.ts";

const base = "/services/data/v65.0/metadata/deployRequest";
const validator = async () =>
  createCandidateTrafficValidator(await loadCandidateOpenAPI());
const nulls = [
  "canceledBy",
  "canceledByName",
  "completedDate",
  "createdBy",
  "createdByName",
  "errorMessage",
  "errorStatusCode",
  "lastModifiedDate",
  "numberTestErrors",
  "startDate",
  "stateDetail",
];
const result = (status: string, details: unknown = null) => ({
  ...Object.fromEntries(nulls.map((k) => [k, null])),
  checkOnly: false,
  createdDate: "2026-12-07T06:33:09.000+0000",
  deployExtensionResults: null,
  details,
  done: status !== "Pending",
  id: "0Af000000000000AAA",
  ignoreWarnings: false,
  notifications: null,
  numberComponentErrors: 0,
  numberComponentsDeployed: 0,
  numberComponentsTotal: 0,
  numberFiles: null,
  numberTestsCompleted: 0,
  numberTestsTotal: 0,
  rollbackOnError: true,
  runTestsEnabled: false,
  status,
  success: false,
  zipSize: null,
});
const options = {
  allowMissingFiles: false,
  autoUpdatePackage: false,
  checkOnly: false,
  ignoreWarnings: false,
  performRetrieve: false,
  purgeOnDelete: false,
  rollbackOnError: true,
  runTests: null,
  singlePackage: true,
  testLevel: "",
};
const json = (status: number, body: unknown) => ({
  status,
  contentType: "application/json",
  body: Buffer.from(JSON.stringify(body)),
});
const post = (
  response: CandidateExchange["response"],
  contentType = "multipart/form-data; boundary=x",
): CandidateExchange => ({
  method: "POST",
  path: base,
  request: { contentType, body: Buffer.from("--x\r\n\x00\xff\r\n--x--") },
  response,
});
const clean = (r: { requestIssues: string[]; responseIssues: string[] }) => {
  assert.deepEqual(r.requestIssues, []);
  assert.deepEqual(r.responseIssues, []);
};

test("REST deployRequest create and status match the description", async () => {
  const v = await validator();
  clean(
    v.validate(
      post(
        json(201, {
          id: "0Af000000000000AAA",
          deployOptions: options,
          deployResult: result("Pending"),
          validatedDeployRequestId: null,
        }),
      ),
    ),
  );
  const details = {
    componentFailures: [],
    componentSuccesses: [],
    retrieveResult: null,
    runTestResult: {
      apexLogId: null,
      codeCoverage: [],
      codeCoverageWarnings: [],
      failures: [],
      flowCoverage: [],
      flowCoverageWarnings: [],
      numFailures: 0,
      numTestsRun: 0,
      successes: [],
      totalTime: 0,
    },
  };
  clean(
    v.validate({
      method: "GET",
      path: base + "/0Af000000000000AAA?includeDetails=true",
      request: { contentType: null },
      response: json(200, {
        id: "0Af000000000000AAA",
        deployOptions: null,
        deployResult: result("Succeeded", details),
        validatedDeployRequestId: null,
      }),
    }),
  );
  const missing = v.validate({
    method: "GET",
    path: base + "/0Af000000000000AAA",
    request: { contentType: null },
    response: json(404, [{ errorCode: "NOT_FOUND", message: "x" }]),
  });
  clean(missing);
  const dropped = result("Pending") as Record<string, unknown>;
  delete dropped.canceledBy;
  assert.deepEqual(
    v.validate(
      post(
        json(201, {
          id: "0Af000000000000AAA",
          deployOptions: options,
          deployResult: dropped,
          validatedDeployRequestId: null,
        }),
      ),
    ).responseIssues,
    ["response-schema"],
  );
  assert.deepEqual(
    v.validate(post(json(201, {}), "application/json")).requestIssues,
    ["request-media"],
  );
});

test("SOAP metadata POST validates XML media in both directions", async () => {
  const v = await validator();
  const xml = (status: number) => ({
    status,
    contentType: "text/xml; charset=UTF-8",
    body: Buffer.from("<soapenv:Envelope/>"),
  });
  const e = (status: number): CandidateExchange => ({
    method: "POST",
    path: "/services/Soap/m/65.0",
    request: { contentType: "text/xml", body: Buffer.from("<Envelope/>") },
    response: xml(status),
  });
  clean(v.validate(e(200)));
  clean(v.validate(e(500)));
  assert.deepEqual(
    v.validate({ ...e(200), response: json(200, {}) }).responseIssues,
    ["response-media"],
  );
  assert.deepEqual(
    v.validate({
      ...e(200),
      request: { contentType: "application/json", body: Buffer.from("{}") },
    }).requestIssues,
    ["request-media"],
  );
});

const describeOf = (recordTypeInfos: unknown): CandidateExchange => ({
  method: "GET",
  path: "/services/data/v65.0/sobjects/Compat_P35_Obj__c/describe",
  request: { contentType: null },
  response: json(200, {
    name: "Compat_P35_Obj__c",
    label: "Compat",
    fields: [],
    childRelationships: [],
    createable: true,
    updateable: true,
    deletable: true,
    queryable: true,
    ...(recordTypeInfos === undefined ? {} : { recordTypeInfos }),
  }),
});
const info = (extra: Record<string, unknown> = {}) => ({
  recordTypeId: "012000000000000AAA",
  name: "Master",
  developerName: "Master",
  master: true,
  active: true,
  available: true,
  defaultRecordTypeMapping: true,
  urls: {
    layout:
      "/services/data/v65.0/sobjects/Compat_P35_Obj__c/describe/layouts/012000000000000AAA",
  },
  ...extra,
});

test("a describe with recordTypeInfos matches ObjectDescribe", async () => {
  const v = await validator();
  clean(v.validate(describeOf(undefined)));
  clean(v.validate(describeOf([info(), info({ master: false })])));
  assert.deepEqual(
    v.validate(describeOf([info({ surprise: 1 })])).responseIssues,
    ["response-schema"],
  );
  assert.deepEqual(
    v.validate(describeOf([{ ...info(), urls: {} }])).responseIssues,
    ["response-schema"],
  );
});

test("RecordType is a read-only setup object like Profile", async () => {
  const v = await validator();
  const row = {
    attributes: {
      type: "RecordType",
      url: "/services/data/v65.0/sobjects/RecordType/012000000000001AAA",
    },
    Id: "012000000000001AAA",
    Name: "Gold",
    DeveloperName: "Gold",
    SobjectType: "Compat_P35_Obj__c",
    IsActive: true,
  };
  const get = (path: string, body: unknown): CandidateExchange => ({
    method: "GET",
    path,
    request: { contentType: null },
    response: json(200, body),
  });
  clean(
    v.validate(
      get("/services/data/v65.0/sobjects/RecordType/012000000000001AAA", row),
    ),
  );
  clean(
    v.validate(
      get("/services/data/v65.0/query?q=SELECT+Id+FROM+RecordType", {
        done: true,
        totalSize: 1,
        records: [row],
      }),
    ),
  );
});

test("global describe includes the forecasting catalog", async () => {
  const v = await validator();
  const names = [
    "Period",
    "ForecastingType",
    "ForecastingQuota",
    "ForecastingAdjustment",
    "ForecastingItem",
  ];
  clean(
    v.validate({
      method: "GET",
      path: "/services/data/v65.0/sobjects",
      request: { contentType: null },
      response: json(200, {
        encoding: "UTF-8",
        maxBatchSize: 1,
        sobjects: names.map((name) => ({
          name,
          label: name,
          fields: [],
          childRelationships: [],
          createable: false,
          updateable: false,
          deletable: false,
          queryable: true,
        })),
      }),
    }),
  );
});
