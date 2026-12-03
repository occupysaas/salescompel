// Public-client lead proofs. Salesforce documents conversion only as a SOAP
// call, which the candidate does not have (G37-01), so JSforce and
// simple-salesforce convert through their generic REST calls. Assertions are
// pure and covered offline.
import assert from "node:assert/strict";
import type { Connection } from "jsforce";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
import {
  trackConversion,
  trackFixtureAttempt,
  type ConvertedRecords,
  type FixtureEvent,
} from "./candidate-acceptance-fixtures.ts";
import {
  assertRefusal,
  assertVisible,
  errorCode,
  pythonProbe,
} from "./candidate-opportunities.ts";
import { recordCli } from "./candidate-opportunity-cli.ts";
import {
  withOpportunityCleanup,
  withOpportunityDiagnostics,
} from "./candidate-opportunity-diagnostics.ts";
import { sfAs } from "./candidate-permissions.ts";
import { sharingUser } from "./candidate-sharing.ts";

export const leadSteps = [
  "leads/jsforce-describe",
  "leads/jsforce-convert",
  "leads/python-convert",
  "leads/cli-create",
  "leads/converted-refused",
  "leads/jsforce-by-role",
];
const conversionFields = [
  "IsConverted",
  "ConvertedDate",
  "ConvertedAccountId",
  "ConvertedContactId",
  "ConvertedOpportunityId",
];
// "Lead fields" of docs/compat/plan-37-leads-conversion.md.
const leadFields = [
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
];
// "Lead statuses" of the same record, by SortOrder.
const leadStatuses = [
  { ApiName: "Open", IsDefault: true, IsConverted: false },
  { ApiName: "Contacted", IsDefault: false, IsConverted: false },
  { ApiName: "Qualified", IsDefault: false, IsConverted: true },
  { ApiName: "Unqualified", IsDefault: false, IsConverted: false },
];
type Row = Record<string, any>;
type Journal = Pick<GateContext, "runId" | "fixtureJournal">;
type Prospect = { LastName: string; Company: string };
type Lead = Prospect & { id: string };
type Conversion = ConvertedRecords & {
  leadId: string;
  success: boolean;
  errors: unknown[];
};
type Options = Parameters<typeof sharingUser>[1] & {
  sfEnv: NodeJS.ProcessEnv;
};

/** Compares the expected fields of a row and ignores its others. */
export function assertFields(row: Row, expected: Row) {
  for (const [name, value] of Object.entries(expected))
    assert.equal(row[name], value, name);
}
export function assertLeadDescribe(lead: { fields: Row[] }, status: Row) {
  const field = (name: string) => {
    const found = lead.fields.find((f) => f.name === name);
    assert.ok(found, name);
    return found;
  };
  for (const name of leadFields) field(name);
  for (const name of ["LastName", "Company"])
    assertFields(field(name), { createable: true, nillable: false });
  for (const name of conversionFields)
    assertFields(field(name), { createable: false, updateable: false });
  assertFields(field("Status"), { defaultedOnCreate: true });
  assert.deepEqual(
    field("Status").picklistValues.map((v: Row) => [v.value, v.defaultValue]),
    leadStatuses.map((s) => [s.ApiName, s.IsDefault]),
  );
  assertFields(status, {
    queryable: true,
    createable: false,
    updateable: false,
    deletable: false,
  });
}
export function assertLeadStatuses(records: Row[]) {
  const flags = (rows: Row[]) =>
    rows.map((r) => [r.ApiName, r.IsDefault, r.IsConverted]);
  assert.deepEqual(flags(records), flags(leadStatuses));
}
/** A record the caller named comes back. Any other is a new one. */
export function assertConversion(
  result: Row,
  expected: {
    leadId: string;
    accountId?: string;
    contactId?: string;
    declined?: boolean;
  },
) {
  assert.deepEqual(Object.keys(result).sort(), [
    "accountId",
    "contactId",
    "errors",
    "leadId",
    "opportunityId",
    "success",
  ]);
  assert.equal(result.success, true);
  assert.deepEqual(result.errors, []);
  assert.equal(result.leadId, expected.leadId);
  if (expected.accountId) assert.equal(result.accountId, expected.accountId);
  else assert.match(result.accountId, /^001[A-Za-z0-9]{15}$/);
  if (expected.contactId) assert.equal(result.contactId, expected.contactId);
  else assert.match(result.contactId, /^003[A-Za-z0-9]{15}$/);
  if (expected.declined) assert.equal(result.opportunityId, null);
  else assert.match(result.opportunityId, /^006[A-Za-z0-9]{15}$/);
}
export function assertConverted(row: Row, result: Row) {
  assertFields(row, {
    Status: "Qualified",
    IsConverted: true,
    ConvertedAccountId: result.accountId,
    ConvertedContactId: result.contactId,
    ConvertedOpportunityId: result.opportunityId,
  });
  assert.match(row.ConvertedDate, /^\d{4}-\d{2}-\d{2}$/);
}

const leadEvent = (c: Journal, tag: string, name: string): FixtureEvent => ({
  schemaVersion: 1,
  runId: c.runId,
  operationId: `p37-${tag}`,
  principal: "admin",
  object: "Lead",
  names: [name],
  kind: "intent",
});
async function createLead<T extends Row & Prospect>(
  c: Journal,
  conn: Connection,
  tag: string,
  data: T,
) {
  const row = await trackFixtureAttempt(
    c.fixtureJournal,
    leadEvent(c, tag, data.LastName),
    () => conn.sobject("Lead").create(data),
  );
  assert.ok(row.success && row.id);
  return { ...data, id: row.id! };
}
/** Converts a lead through JSforce and journals the records it becomes. */
export async function convertLead(
  c: Journal,
  conn: Pick<Connection, "requestPost">,
  tag: string,
  lead: Lead,
  args: Row,
) {
  const settle = await trackConversion(
    c.fixtureJournal,
    { runId: c.runId, operationId: `p37-${tag}`, principal: "admin" },
    lead,
    args,
  );
  let result: Conversion;
  try {
    result = await conn.requestPost<Conversion>(
      `/services/data/v65.0/candidate/leads/${lead.id}/convert`,
      args,
    );
  } catch (error) {
    // Only an error code is an answer. After a lost one, records may exist.
    if (typeof (error as { errorCode?: unknown })?.errorCode === "string")
      await settle(null);
    throw error;
  }
  await settle(result);
  return result;
}
/** Later steps and gates expect the seeded default, whatever happens here. */
export async function withPrivateLeads<T>(
  setDefault: (access: "None" | "ReadEditTransfer") => Promise<unknown>,
  perform: () => Promise<T>,
): Promise<T> {
  try {
    await setDefault("None");
    return await perform();
  } finally {
    await setDefault("ReadEditTransfer");
  }
}

export async function leadFlows(c: GateContext, o: Options) {
  const context = { step: "jsforce-describe", check: "start" };
  return withOpportunityDiagnostics(
    context,
    () => proveLeads(c, o, context),
    console.error,
    "Lead",
  );
}
async function proveLeads(
  c: GateContext,
  o: Options,
  context: { step: string; check: string },
) {
  const passed = (id: string) => o.passed(id, "leads");
  context.check = "describe-fields-and-statuses";
  assertLeadDescribe(
    await o.admin.sobject("Lead").describe(),
    await o.admin.sobject("LeadStatus").describe(),
  );
  context.check = "status-query-order-and-flags";
  const statuses = await o.admin.query(
    "SELECT ApiName, IsDefault, IsConverted FROM LeadStatus ORDER BY SortOrder",
  );
  assertLeadStatuses(statuses.records);
  passed("jsforce-describe");

  context.step = "jsforce-convert";
  context.check = "provision-owner";
  const owner = await sharingUser(c, o, "lead-owner");
  const read = (object: string, id: string) =>
    owner.conn.sobject(object).retrieve(id);
  const name = `p37-${c.runId}`;
  const open = { Status: "Open", IsConverted: false };
  const qualify = { convertedStatus: "Qualified" };
  context.check = "create-lead";
  const first = await createLead(c, owner.conn, "first", {
    FirstName: "Pat",
    LastName: name,
    Company: name + " company",
    Email: name + "@example.invalid",
    Phone: "100",
    City: "Berlin",
    Country: "Germany",
    LeadSource: "Web",
    Rating: "Hot",
  });
  context.check = "new-lead-is-open";
  assertFields(await read("Lead", first.id), open);
  context.check = "convert-into-new-records";
  const converted = await convertLead(c, owner.conn, "convert", first, {
    ...qualify,
    opportunityName: name + " deal",
  });
  assertConversion(converted, { leadId: first.id });
  const { accountId, contactId, opportunityId } = converted;
  context.check = "read-back-lead";
  assertConverted(await read("Lead", first.id), converted);
  context.check = "read-back-account";
  assertFields(await read("Account", accountId), {
    Name: first.Company,
    Phone: first.Phone,
    BillingCity: first.City,
    BillingCountry: first.Country,
    Rating: first.Rating,
    AccountSource: first.LeadSource,
    OwnerId: owner.id,
  });
  context.check = "read-back-contact";
  assertFields(await read("Contact", contactId), {
    FirstName: first.FirstName,
    LastName: first.LastName,
    Email: first.Email,
    Phone: first.Phone,
    MailingCity: first.City,
    LeadSource: first.LeadSource,
    AccountId: accountId,
    OwnerId: owner.id,
  });
  context.check = "read-back-opportunity";
  assertFields(await read("Opportunity", opportunityId!), {
    Name: name + " deal",
    StageName: "Qualify",
    LeadSource: first.LeadSource,
    AccountId: accountId,
    OwnerId: owner.id,
  });
  context.check = "one-primary-contact-role";
  const roles = await owner.conn.query(
    `SELECT ContactId, IsPrimary FROM OpportunityContactRole WHERE OpportunityId = '${opportunityId}'`,
  );
  assert.equal(roles.totalSize, 1);
  assert.equal(roles.records.length, 1);
  assertFields(roles.records[0], { ContactId: contactId, IsPrimary: true });
  passed("jsforce-convert");

  context.step = "python-convert";
  context.check = "create-second-lead";
  const second = await createLead(c, owner.conn, "second", {
    LastName: name + " second",
    Company: name + " second company",
    Phone: "200",
    Website: "https://example.invalid",
  });
  context.check = "convert-into-existing-records";
  // This conversion creates nothing, so there is nothing to journal.
  const merged = await pythonProbe(c, owner.token, "--lead-convert", {
    COMPAT_PROBE_LEAD: second.id,
    COMPAT_PROBE_BODY: JSON.stringify({
      ...qualify,
      accountId,
      contactId,
      doNotCreateOpportunity: true,
    }),
  });
  assertConversion(merged, {
    leadId: second.id,
    accountId,
    contactId,
    declined: true,
  });
  context.check = "read-back-second-lead";
  assertConverted(await read("Lead", second.id), merged);
  context.check = "only-empty-fields-filled";
  assertFields(await read("Account", accountId), {
    Name: first.Company,
    Phone: first.Phone,
    Website: second.Website,
  });
  assertFields(await read("Contact", contactId), { LastName: first.LastName });
  passed("python-convert");

  context.step = "cli-create";
  context.check = "login-access-token";
  assert.ok(o.admin.accessToken);
  const adminEnv = { ...o.sfEnv, SF_ACCESS_TOKEN: o.admin.accessToken };
  const sf = await recordCli(
    (args) =>
      sfAs(c, adminEnv, args, {
        prefix: "Lead",
        stage: context.step,
        check: context.check,
      }),
    "p37-admin-" + c.runId,
    c.url,
  );
  context.check = "create-record";
  const cliName = name + " cli";
  const cli = await trackFixtureAttempt(
    c.fixtureJournal,
    leadEvent(c, "cli", cliName),
    () =>
      sf.create("Lead", `LastName='${cliName}' Company='${cliName} company'`),
  );
  assert.ok(cli.success && cli.id);
  context.check = "query-round-trip";
  const cliRows = await sf.query(
    `SELECT Id, LastName, Status, IsConverted FROM Lead WHERE Id = '${cli.id}'`,
  );
  assertVisible(cliRows, cli.id, true);
  assertFields(cliRows.records[0], { LastName: cliName, ...open });
  passed("cli-create");

  context.step = "converted-refused";
  const updateCode = (lead: Lead, values: Row) =>
    errorCode(owner.conn.sobject("Lead").update({ Id: lead.id, ...values }));
  const convertCode = (user: { conn: Connection }, tag: string, lead: Lead) =>
    errorCode(convertLead(c, user.conn, tag, lead, qualify));
  context.check = "update-converted-lead";
  assertRefusal(
    await updateCode(first, { Title: "CEO" }),
    "CANNOT_UPDATE_CONVERTED_LEAD",
  );
  context.check = "convert-converted-lead";
  assertRefusal(
    await convertCode(owner, "again", first),
    "CANNOT_UPDATE_CONVERTED_LEAD",
  );
  context.check = "create-fresh-lead";
  const fresh = await createLead(c, owner.conn, "fresh", {
    LastName: name + " fresh",
    Company: name + " fresh company",
  });
  context.check = "set-converted-status";
  assertRefusal(
    await updateCode(fresh, { Status: "Qualified" }),
    "FIELD_INTEGRITY_EXCEPTION",
  );
  context.check = "set-conversion-field";
  assertRefusal(
    await updateCode(fresh, { IsConverted: true }),
    "INVALID_FIELD_FOR_INSERT_UPDATE",
  );
  context.check = "fresh-lead-unchanged";
  assertFields(await read("Lead", fresh.id), open);
  passed("converted-refused");

  context.step = "jsforce-by-role";
  context.check = "provision-reader-and-peer";
  const reader = await sharingUser(c, o, "lead-reader", "Read Only");
  const peer = await sharingUser(c, o, "lead-peer");
  const freshQuery = `SELECT Id FROM Lead WHERE Id = '${fresh.id}'`;
  context.check = "read-only-profile-sees-lead";
  assertVisible(await reader.conn.query(freshQuery), fresh.id, true);
  context.check = "read-only-profile-cannot-convert";
  assertRefusal(
    await convertCode(reader, "read-only", fresh),
    "INSUFFICIENT_ACCESS_OR_READONLY",
  );
  const setDefault = (access: string) =>
    withOpportunityCleanup(context, `default-Lead-${access}`, () =>
      o.command([
        "sharing",
        "set-default",
        "--tenant",
        c.tenants.first,
        "--object",
        "Lead",
        "--access",
        access,
      ]),
    );
  await withPrivateLeads(setDefault, async () => {
    context.check = "private-lead-hidden-from-peer";
    assertVisible(await peer.conn.query(freshQuery), fresh.id, false);
    context.check = "hidden-lead-cannot-be-converted";
    assertRefusal(await convertCode(peer, "hidden", fresh), "NOT_FOUND");
    context.check = "share-lead-with-peer";
    const share = await owner.conn.sobject("LeadShare").create({
      LeadId: fresh.id,
      UserOrGroupId: peer.id,
      LeadAccessLevel: "Edit",
    });
    assert.ok(share.success && share.id);
    context.check = "peer-converts-shared-lead";
    const shared = await convertLead(c, peer.conn, "shared", fresh, qualify);
    assertConversion(shared, { leadId: fresh.id });
    context.check = "new-records-belong-to-lead-owner";
    for (const [object, id] of [
      ["Account", shared.accountId],
      ["Contact", shared.contactId],
      ["Opportunity", shared.opportunityId!],
    ])
      assertFields(await o.admin.sobject(object).retrieve(id), {
        OwnerId: owner.id,
      });
  });
  passed("jsforce-by-role");
}
