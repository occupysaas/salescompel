import assert from "node:assert/strict";
import type { Connection } from "jsforce";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
import { sharingUser } from "./candidate-sharing.ts";
import { api } from "./candidate-reports.ts";
import {
  removeLeadFixtures,
  type LeadFixtures,
} from "./candidate-leads-cleanup.ts";
import { withReportCleanup } from "./candidate-reports-assertions.ts";
import type { LeadConvertResult } from "../../../../web/src/records/lead-convert-state.ts";

export function assertLeadRow(
  rows: Record<string, unknown>[],
  expected: Record<string, unknown>,
) {
  assert.equal(rows.length, 1);
  for (const [field, value] of Object.entries(expected))
    assert.equal(rows[0][field], value, field);
}

export async function leadFlows(
  c: GateContext,
  o: Parameters<typeof sharingUser>[1],
  readOnly: Connection,
) {
  const standard = await sharingUser(c, o, "lead-converter");
  for (const [principal, conn] of [
    ["admin", o.admin],
    ["standard", standard.conn],
  ] as const) {
    const cleanup: LeadFixtures = [];
    await withReportCleanup(
      async () => {
        const query = async (soql: string) =>
          (await conn.query<Record<string, unknown>>(soql)).records;
        const checkRow = async (
          object: string,
          id: string,
          expected: Record<string, unknown>,
        ) =>
          assertLeadRow(
            await query(
              `SELECT ${Object.keys(expected).join(", ")} FROM ${object} WHERE Id = '${id}'`,
            ),
            expected,
          );
        const statuses = await query(
          "SELECT ApiName FROM LeadStatus WHERE IsConverted = true ORDER BY SortOrder",
        );
        const convertedStatus = statuses[0]?.ApiName;
        assert.ok(
          typeof convertedStatus === "string" && convertedStatus.length,
        );
        const tag = `p37-${principal}-${c.runId}`;
        const contact = {
          FirstName: "Acceptance",
          LastName: tag,
          Email: tag + "@example.invalid",
        };
        const company = tag + " company";
        const lead = await conn
          .sobject("Lead")
          .create({ ...contact, Company: company });
        assert.ok(lead.success && lead.id);
        cleanup.push(["Lead", lead.id]);
        const path = `leads/${lead.id}/convert`;
        if (principal === "admin") {
          assert.equal(
            (
              await api<{ convertLeads: boolean }>(
                readOnly,
                "leads/permissions",
              )
            ).convertLeads,
            false,
          );
          await assert.rejects(
            api(readOnly, path, "POST", { convertedStatus }),
            { errorCode: "INSUFFICIENT_ACCESS" },
          );
          await checkRow("Lead", lead.id, { IsConverted: false });
          o.passed("read-only", "leads");
        }
        const r = await api<LeadConvertResult>(conn, path, "POST", {
          convertedStatus,
        });
        for (const [object, id] of [
          ["Account", r.accountId],
          ["Contact", r.contactId],
          ["Opportunity", r.opportunityId],
        ] as const)
          if (id) cleanup.push([object, id]);
        assert.equal(r.leadId, lead.id);
        assert.ok(r.accountId && r.contactId && r.opportunityId);
        const roles = await query(
          `SELECT Id, ContactId, IsPrimary, Role FROM OpportunityContactRole WHERE OpportunityId = '${r.opportunityId}'`,
        );
        for (const role of roles)
          cleanup.push(["OpportunityContactRole", String(role.Id)]);
        assertLeadRow(roles, {
          ContactId: r.contactId,
          Role: null,
          IsPrimary: true,
        });
        await checkRow("Account", r.accountId, { Name: company });
        await checkRow("Contact", r.contactId, {
          ...contact,
          AccountId: r.accountId,
        });
        await checkRow("Opportunity", r.opportunityId, {
          Name: company,
          AccountId: r.accountId,
        });
        await checkRow("Lead", lead.id, {
          IsConverted: true,
          ConvertedAccountId: r.accountId,
          ConvertedContactId: r.contactId,
          ConvertedOpportunityId: r.opportunityId,
        });
        await assert.rejects(
          conn
            .sobject("Lead")
            .update({ Id: lead.id, Company: company + " edited" }),
          { errorCode: "CANNOT_UPDATE_CONVERTED_LEAD" },
        );
      },
      () =>
        removeLeadFixtures(cleanup, principal, async (object, id) => {
          assert.ok((await conn.sobject(object).destroy(id)).success);
        }),
    );
    o.passed(principal, "leads");
  }
}
