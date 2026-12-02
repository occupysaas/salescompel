import type { GateContext } from "./candidate-acceptance-preflight.ts";
import { schemaOperation } from "./candidate-schema-runtime.ts";
import { createFieldTypeFixtures } from "./candidate-schema-field-fixtures.ts";

/** Shared, journaled setup; no schema acceptance assertions or client probes. */
export async function provisionSchemaFixtures(c: GateContext): Promise<void> {
  const object = "P27_" + c.runId.slice(0, 12) + "__c",
    accountField = "P27_" + c.runId.slice(0, 12) + "_Note__c";
  for (const [tenant, label] of [
    [c.tenants.first, "Projects"],
    [c.tenants.other, "Other projects"],
  ]) {
    await schemaOperation(c, { Tenant: tenant, Kind: "object", Name: object }, [
      "schema",
      "object",
      "create",
      "--tenant",
      tenant,
      "--name",
      object,
      "--label",
      "Project",
      "--plural-label",
      label,
    ]);
    await schemaOperation(
      c,
      { Tenant: tenant, Kind: "field", Object: object, Name: "Notes__c" },
      [
        "schema",
        "field",
        "create",
        "--tenant",
        tenant,
        "--object",
        object,
        "--name",
        "Notes__c",
        "--label",
        "Notes",
        "--type",
        "Text",
        "--length",
        tenant === c.tenants.first ? "80" : "40",
      ],
    );
  }
  await schemaOperation(
    c,
    {
      Tenant: c.tenants.first,
      Kind: "field",
      Object: "Account",
      Name: accountField,
    },
    [
      "schema",
      "field",
      "create",
      "--tenant",
      c.tenants.first,
      "--object",
      "Account",
      "--name",
      accountField,
      "--label",
      "Plan 27 note",
      "--type",
      "Text",
      "--length",
      "80",
    ],
  );
  await schemaOperation(
    c,
    {
      Tenant: c.tenants.first,
      Kind: "field",
      Object: object,
      Name: "Markup__c",
    },
    [
      "schema",
      "field",
      "create",
      "--tenant",
      c.tenants.first,
      "--object",
      object,
      "--name",
      "Markup__c",
      "--label",
      "<img src=x onerror=alert(1)>",
      "--type",
      "Text",
      "--length",
      "80",
    ],
  );
  await schemaOperation(
    c,
    {
      Tenant: c.tenants.first,
      Kind: "field",
      Object: object,
      Name: "Compat_Key__c",
    },
    [
      "schema",
      "field",
      "create",
      "--tenant",
      c.tenants.first,
      "--object",
      object,
      "--name",
      "Compat_Key__c",
      "--label",
      "Project key",
      "--type",
      "Text",
      "--length",
      "80",
    ],
  );
  c.env.CANDIDATE_CUSTOM_OBJECT = object;
  await createFieldTypeFixtures(c);
}
