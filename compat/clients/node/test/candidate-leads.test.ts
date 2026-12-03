// Offline checks of the lead proofs: their coverage, assertions and commands.
import test from "node:test";
import assert from "node:assert/strict";
import {
  assessCoverage,
  requiredCoverage,
} from "../src/candidate-acceptance-contract.ts";
import {
  assertConversion,
  assertConverted,
  assertFields,
  assertLeadDescribe,
  assertLeadStatuses,
  leadSteps,
  withPrivateLeads,
} from "../src/candidate-leads.ts";
import { opportunityCli, recordCli } from "../src/candidate-opportunity-cli.ts";
import { withOpportunityDiagnostics } from "../src/candidate-opportunity-diagnostics.ts";

type Row = Record<string, any>;
const steps = [
  "leads/jsforce-describe",
  "leads/jsforce-convert",
  "leads/python-convert",
  "leads/cli-create",
  "leads/converted-refused",
  "leads/jsforce-by-role",
];
const journeys = [
  "lead journey en_US",
  "lead journey iw",
  "lead converts into existing records",
  "lead converted elsewhere",
  "lead read-only view",
];

for (const [suite, ids] of [
  ["oauth", steps],
  ["connected-browser", journeys],
] as const)
  test(`lead proofs are mandatory in ${suite} and cannot be skipped`, () => {
    const base = {
      schemaVersion: 1 as const,
      runId: "a".repeat(24),
      suite,
      complete: true,
      exitCode: 0,
      tests: requiredCoverage[suite].map((id) => ({
        id,
        outcome: "passed" as const,
      })),
    };
    assert.equal(assessCoverage(suite, base).outcome, "passed");
    for (const id of ids)
      for (const tests of [
        base.tests.filter((t) => t.id !== id),
        base.tests.map((t) =>
          t.id === id ? { ...t, outcome: "skipped" as const } : t,
        ),
      ])
        assert.equal(
          assessCoverage(suite, { ...base, tests }).outcome,
          "failed",
          id,
        );
  });

test("lead steps are exactly the mandatory ones, in order", () => {
  assert.deepEqual(leadSteps, steps);
});

test("field comparison is strict and ignores other fields", () => {
  const row = { LastName: "p37-lead", Phone: "100", IsPrimary: false };
  assertFields(row, { LastName: "p37-lead", IsPrimary: false });
  for (const expected of [
    { LastName: "p37-other" },
    { Phone: 100 },
    { IsPrimary: null },
    { Website: null },
  ])
    assert.throws(() => assertFields(row, expected), assert.AssertionError);
});

const conversionFields = [
  "IsConverted",
  "ConvertedDate",
  "ConvertedAccountId",
  "ConvertedContactId",
  "ConvertedOpportunityId",
];
const picklist = [
  { value: "Open", defaultValue: true },
  { value: "Contacted", defaultValue: false },
  { value: "Qualified", defaultValue: false },
  { value: "Unqualified", defaultValue: false },
];
const fields: Row[] = [
  "Salutation",
  "FirstName",
  "LastName",
  "Name",
  "Company",
  "Title",
  "Email",
  "Phone",
  "MobilePhone",
  "Fax",
  "Website",
  "Street",
  "City",
  "State",
  "PostalCode",
  "Country",
  "Address",
  "Status",
  "LeadSource",
  "Rating",
  "Industry",
  "AnnualRevenue",
  "NumberOfEmployees",
  "Description",
  "OwnerId",
  ...conversionFields,
].map((name) => ({
  name,
  createable: !conversionFields.includes(name),
  updateable: !conversionFields.includes(name),
  nillable: name !== "LastName" && name !== "Company",
  defaultedOnCreate: name === "Status",
  picklistValues: name === "Status" ? picklist : [],
}));
const statusObject = {
  queryable: true,
  createable: false,
  updateable: false,
  deletable: false,
};

test("lead describe needs every recorded field, flag and status", () => {
  const refused = (label: string, lead: Row[], status: Row = statusObject) =>
    assert.throws(
      () => assertLeadDescribe({ fields: lead }, status),
      assert.AssertionError,
      label,
    );
  const changed = (name: string, values: Row) =>
    fields.map((f) => (f.name === name ? { ...f, ...values } : f));
  assertLeadDescribe({ fields }, statusObject);
  for (const { name } of fields)
    refused(
      `without ${name}`,
      fields.filter((f) => f.name !== name),
    );
  for (const name of conversionFields)
    for (const flag of ["createable", "updateable"])
      refused(`${name} ${flag}`, changed(name, { [flag]: true }));
  for (const name of ["LastName", "Company"]) {
    refused(`${name} not createable`, changed(name, { createable: false }));
    refused(`${name} nillable`, changed(name, { nillable: true }));
  }
  refused("no default", changed("Status", { defaultedOnCreate: false }));
  const lists = {
    "a missing status": picklist.slice(0, 3),
    "an extra status": [...picklist, { value: "New", defaultValue: false }],
    "another order": [...picklist].reverse(),
    "another default status": picklist.map((v) => ({
      ...v,
      defaultValue: v.value === "Contacted",
    })),
  };
  for (const [label, picklistValues] of Object.entries(lists))
    refused(label, changed("Status", { picklistValues }));
  for (const flag of ["createable", "updateable", "deletable"])
    refused(`LeadStatus ${flag}`, fields, { ...statusObject, [flag]: true });
  refused("LeadStatus hidden", fields, { ...statusObject, queryable: false });
});

test("lead statuses need their exact order and flags", () => {
  const statuses = [
    { ApiName: "Open", IsDefault: true, IsConverted: false },
    { ApiName: "Contacted", IsDefault: false, IsConverted: false },
    { ApiName: "Qualified", IsDefault: false, IsConverted: true },
    { ApiName: "Unqualified", IsDefault: false, IsConverted: false },
  ];
  assertLeadStatuses(statuses);
  for (const rows of [
    [],
    statuses.slice(0, 3),
    [...statuses].reverse(),
    [...statuses, { ...statuses[1], ApiName: "New" }],
    statuses.map((s) => ({ ...s, IsDefault: s.ApiName === "Contacted" })),
    statuses.map((s) => ({ ...s, IsConverted: s.ApiName === "Contacted" })),
  ])
    assert.throws(() => assertLeadStatuses(rows), assert.AssertionError);
});

const result = {
  leadId: "00Q000000000001AAA",
  accountId: "001000000000001AAA",
  contactId: "003000000000001AAA",
  opportunityId: "006000000000001AAA",
  success: true,
  errors: [],
};
const otherAccount = "001000000000002AAA";
const otherContact = "003000000000002AAA";

test("a conversion result has the documented members and names the records", () => {
  const { leadId, accountId, contactId } = result;
  const given = { leadId, accountId, contactId };
  const refused = (
    label: string,
    answer: Row,
    expected: Parameters<typeof assertConversion>[1] = { leadId },
  ) =>
    assert.throws(
      () => assertConversion(answer, expected),
      assert.AssertionError,
      label,
    );
  assertConversion(result, { leadId });
  assertConversion(result, given);
  assertConversion(
    { ...result, opportunityId: null },
    { ...given, declined: true },
  );
  for (const member of Object.keys(result)) {
    const rest: Row = { ...result };
    delete rest[member];
    refused(`no ${member}`, rest);
  }
  const changes = {
    "an extra member": { ownerId: accountId },
    "no success": { success: false },
    "an error entry": { errors: [{ message: "p37" }] },
    "another lead": { leadId: "00Q000000000002AAA" },
    "a contact as the account": { accountId: contactId },
    "an account as the contact": { contactId: accountId },
    "an account as the opportunity": { opportunityId: accountId },
    "an opportunity missing": { opportunityId: null },
  };
  for (const [label, change] of Object.entries(changes))
    refused(label, { ...result, ...change });
  for (const key of ["accountId", "contactId", "opportunityId"] as const)
    refused(`a short ${key}`, { ...result, [key]: result[key].slice(0, 15) });
  refused("a declined opportunity", result, { leadId, declined: true });
  refused("another account", { ...result, accountId: otherAccount }, given);
  refused("another contact", { ...result, contactId: otherContact }, given);
});

test("a converted lead has the converted status, a date and its records", () => {
  const row = {
    Status: "Qualified",
    IsConverted: true,
    ConvertedDate: "2026-12-03",
    ConvertedAccountId: result.accountId,
    ConvertedContactId: result.contactId,
    ConvertedOpportunityId: result.opportunityId,
  };
  assertConverted(row, result);
  assertConverted(
    { ...row, ConvertedOpportunityId: null },
    { ...result, opportunityId: null },
  );
  for (const change of [
    { Status: "Open" },
    { IsConverted: false },
    { ConvertedDate: null },
    { ConvertedDate: "2026-12-03T00:00:00.000Z" },
    { ConvertedAccountId: otherAccount },
    { ConvertedContactId: otherContact },
    { ConvertedOpportunityId: null },
  ])
    assert.throws(
      () => assertConverted({ ...row, ...change }, result),
      assert.AssertionError,
      JSON.stringify(change),
    );
});

for (const failure of ["nothing", "None", "proof", "ReadEditTransfer"])
  test(`leads are private for the proof and reopened whatever fails: ${failure}`, async () => {
    const events: string[] = [];
    const action = async (name: string) => {
      events.push(name);
      if (name === failure) throw new Error(name);
    };
    const run = withPrivateLeads(action, () => action("proof"));
    if (failure === "nothing") await run;
    else await assert.rejects(run, { message: failure });
    assert.deepEqual(
      events,
      failure === "None"
        ? ["None", "ReadEditTransfer"]
        : ["None", "proof", "ReadEditTransfer"],
    );
  });

const url = "https://localhost:8443";
function fakeCli() {
  const calls: string[][] = [];
  const run = async (args: string[]) => {
    calls.push(args);
    return { exit: 0, json: { result: { id: "00Q", success: true } } };
  };
  return { calls, run };
}

test("record CLI logs in under its alias first and passes object and values on", async () => {
  const { calls, run } = fakeCli();
  const sf = await recordCli(run, "p37-admin-run", url);
  assert.deepEqual(calls, [
    [
      "org",
      "login",
      "access-token",
      "--instance-url",
      url,
      "--alias",
      "p37-admin-run",
      "--no-prompt",
    ],
  ]);
  const target = ["--target-org", "p37-admin-run", "--api-version", "65.0"];
  const values = "LastName='p37 cli' Company='p37 cli company'";
  const query = "SELECT Id FROM Lead";
  await sf.create("Lead", values);
  await sf.query(query);
  assert.deepEqual(calls.slice(1), [
    ["data", "create", "record", ...target, "-s", "Lead", "--values", values],
    ["data", "query", ...target, "--query", query],
  ]);
});

test("opportunity CLI keeps its exact data commands", async () => {
  const { calls, run } = fakeCli();
  const sf = await opportunityCli(run, "run", url);
  await sf.create("p38 cli");
  await sf.query("006");
  const target = ["--target-org", "p38-admin-run", "--api-version", "65.0"];
  assert.deepEqual(calls.slice(1), [
    [
      "data",
      "create",
      "record",
      ...target,
      "-s",
      "Opportunity",
      "--values",
      "Name='p38 cli' StageName=Qualify CloseDate=2026-12-31",
    ],
    [
      "data",
      "query",
      ...target,
      "--query",
      "SELECT Id, Name, StageName FROM Opportunity WHERE Id = '006'",
    ],
  ]);
});

test("a lead failure is reported under its own label without its content", async () => {
  const messages: string[] = [];
  const failure = new Error("synthetic-token-must-stay-private");
  await assert.rejects(
    withOpportunityDiagnostics(
      { step: "jsforce-convert", check: "read-back-lead" },
      async () => {
        throw failure;
      },
      (message) => messages.push(message),
      "Lead",
    ),
    (error) => error === failure,
  );
  assert.deepEqual(messages, [
    "Lead check failed: jsforce-convert read-back-lead",
  ]);
});
