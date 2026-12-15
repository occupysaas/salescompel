import assert from "node:assert/strict";
import test from "node:test";
import { loadCandidateOpenAPI } from "../src/candidate-openapi-contract.ts";

const source = "docs/compat/plan-52-activity-email.md";

test("email object operations cite the Plan 52 compatibility record", async () => {
  const doc = (await loadCandidateOpenAPI()) as Record<string, any>;
  for (const object of ["EmailMessage", "EmailMessageRelation"]) {
    for (const [suffix, method, verb] of [
      ["/describe", "get", "Describe"],
      ["", "post", "Create"],
      ["/{recordId}", "get", "Read"],
      ["/{recordId}", "patch", "Update"],
      ["/{recordId}", "delete", "Delete"],
    ]) {
      const path = `/services/data/v65.0/sobjects/${object}${suffix}`;
      const operation = doc.paths[path]?.[method];
      assert.ok(operation, `${method} ${path}`);
      const note =
        doc.paths[`/services/data/v65.0/sobjects/Note${suffix}`][method];
      assert.deepEqual(operation.parameters, note.parameters);
      assert.deepEqual(
        Object.keys(operation.responses),
        Object.keys(note.responses),
      );
      assert.equal(operation.operationId, `candidate${verb}${object}`);
      assert.equal(operation["x-source"], source);
    }
  }
});

test("the email action, its settings and the resource map are described", async () => {
  const doc = (await loadCandidateOpenAPI()) as Record<string, any>;
  const base = "/services/data/v65.0";
  for (const [path, method, id] of [
    [`${base}/actions`, "get", "candidateActionsIndex"],
    [`${base}/actions/standard`, "get", "candidateActionsStandard"],
    [
      `${base}/actions/standard/emailSimple`,
      "get",
      "candidateDescribeEmailSimple",
    ],
    [
      `${base}/actions/standard/emailSimple`,
      "post",
      "candidateInvokeEmailSimple",
    ],
    [`${base}/candidate/email/settings`, "get", "candidateEmailSettings"],
  ]) {
    const operation = doc.paths[path]?.[method];
    assert.ok(operation, `${method} ${path}`);
    assert.equal(operation.operationId, id);
    assert.equal(operation["x-source"], source);
  }
  const schemas = doc.components.schemas;
  assert.ok(schemas.Resources.required.includes("actions"));
  assert.equal(schemas.Resources.properties.actions.const, `${base}/actions`);
  assert.deepEqual(schemas.EmailSettings.required, ["enabled", "sendEmail"]);
  assert.equal(schemas.ActionDescribe.properties.outputs.maxItems, 0);
  const invoke = doc.paths[`${base}/actions/standard/emailSimple`].post;
  assert.deepEqual(invoke.requestBody.content["application/json"].schema, {
    $ref: "#/components/schemas/EmailSimpleRequest",
  });
  assert.deepEqual(
    Object.keys(schemas.EmailSimpleRequest.properties.inputs.items.properties)
      .length,
    20,
  );
});

test("Send Email is a system permission on profiles and permission sets", async () => {
  const doc = (await loadCandidateOpenAPI()) as Record<string, any>;
  for (const name of [
    "ProfileRead",
    "PermissionSetRead",
    "PermissionSetCreate",
    "PermissionSetPatch",
  ]) {
    assert.equal(
      doc.components.schemas[name].properties.PermissionsEmailSingle.type,
      "boolean",
      name,
    );
  }
});
