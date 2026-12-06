import assert from "node:assert/strict";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
import type { sharingUser } from "./candidate-sharing.ts";
import { assertLeadRow } from "./candidate-leads.ts";
import {
  removeLeadFixtures,
  type LeadFixtures,
} from "./candidate-leads-cleanup.ts";
import { withReportCleanup } from "./candidate-reports-assertions.ts";
import { api } from "./candidate-reports.ts";
import { pythonProbe } from "./candidate-opportunities.ts";
import { recordCli } from "./candidate-opportunity-cli.ts";
import { sfAs } from "./candidate-permissions.ts";
import { assertFields } from "./candidate-products.ts";
import type { LeadConvertResult } from "../../../../web/src/records/lead-convert-state.ts";

export async function campaignFlows(
  c: GateContext,
  o: Parameters<typeof sharingUser>[1] & { sfEnv: NodeJS.ProcessEnv },
) {
  const conn = o.admin;
  const tag = "p41-" + c.runId;
  const cleanup: LeadFixtures = [];
  const create = async (object: string, fields: Record<string, string>) => {
    const row = await conn.sobject(object).create(fields);
    assert.ok(row.success && row.id);
    cleanup.push([object, row.id]);
    return row.id;
  };
  await withReportCleanup(
    async () => {
      const older = await create("Campaign", { Name: tag + " older" });
      const campaign = await create("Campaign", { Name: tag });
      const statuses = await conn.query(
        `SELECT Label,SortOrder,IsDefault,HasResponded FROM CampaignMemberStatus WHERE CampaignId = '${campaign}' ORDER BY SortOrder`,
      );
      assert.equal(statuses.records.length, 2);
      assertFields(statuses.records[0]!, {
        Label: "Sent",
        SortOrder: 1,
        IsDefault: true,
        HasResponded: false,
      });
      assertFields(statuses.records[1]!, {
        Label: "Responded",
        SortOrder: 2,
        IsDefault: false,
        HasResponded: true,
      });
      const lead = await create("Lead", { Company: tag, LastName: tag });
      const contact = await create("Contact", { LastName: tag + " contact" });
      // Members cascade with their campaign or person, including after conversion.
      const members = conn.sobject("CampaignMember");
      assert.ok(
        (await members.create({ CampaignId: older, LeadId: lead })).success,
      );
      const member = await members.create({
        CampaignId: campaign,
        LeadId: lead,
      });
      assert.ok(member.success && member.id);
      assertFields(await members.retrieve(member.id), {
        Status: "Sent",
        HasResponded: false,
      });
      const second = await members.create({
        CampaignId: campaign,
        ContactId: contact,
      });
      assert.ok(second.success && second.id);
      assert.ok(
        (await members.update({ Id: second.id, Status: "Responded" })).success,
      );
      assertFields(await members.retrieve(second.id), {
        Status: "Responded",
        HasResponded: true,
      });
      await assert.rejects(
        members.create({ CampaignId: campaign, ContactId: contact }),
        { errorCode: "DUPLICATE_VALUE", message: "Already a campaign member." },
      );
      o.passed("jsforce-members", "campaigns");

      const converted = await conn.query<{ ApiName: string }>(
        "SELECT ApiName FROM LeadStatus WHERE IsConverted = true ORDER BY SortOrder",
      );
      const result = await api<LeadConvertResult>(
        conn,
        `leads/${lead}/convert`,
        "POST",
        { convertedStatus: converted.records[0]!.ApiName },
      );
      for (const [object, id] of [
        ["Account", result.accountId],
        ["Contact", result.contactId],
        ["Opportunity", result.opportunityId],
      ] as const)
        if (id) cleanup.push([object, id]);
      assert.ok(result.contactId && result.opportunityId);
      const roles = await conn.query<{ Id: string }>(
        `SELECT Id FROM OpportunityContactRole WHERE OpportunityId = '${result.opportunityId}'`,
      );
      for (const role of roles.records)
        cleanup.push(["OpportunityContactRole", role.Id]);
      assertFields(await members.retrieve(member.id), {
        LeadId: lead,
        ContactId: result.contactId,
        Type: "Contact",
        Status: "Sent",
        HasResponded: false,
      });
      const token = conn.accessToken;
      assert.ok(token);
      const cli = await recordCli(
        (args) =>
          sfAs(c, { ...o.sfEnv, SF_ACCESS_TOKEN: token }, args, {
            prefix: "Campaign",
            stage: "cli-attribution",
            check: "opportunity",
          }),
        tag,
        c.url,
      );
      assertLeadRow(
        (
          await cli.query(
            `SELECT CampaignId FROM Opportunity WHERE Id = '${result.opportunityId}'`,
          )
        ).records,
        { CampaignId: campaign },
      );
      o.passed("cli-attribution", "campaigns");

      const totals = {
        NumberOfLeads: 1,
        NumberOfConvertedLeads: 1,
        NumberOfContacts: 2,
        NumberOfResponses: 1,
        NumberOfOpportunities: 1,
        NumberOfWonOpportunities: 0,
        AmountAllOpportunities: 0,
        AmountWonOpportunities: 0,
      };
      const checkTotals = async (expected: typeof totals) => {
        const rows = await pythonProbe(c, token, "--campaigns-query", {
          COMPAT_PROBE_QUERY: `SELECT ${Object.keys(totals).join(",")} FROM Campaign WHERE Id = '${campaign}'`,
        });
        assertLeadRow(rows.records, expected);
      };
      await checkTotals(totals);
      assert.ok(
        (
          await conn.sobject("Opportunity").update({
            Id: result.opportunityId,
            StageName: "Closed Won",
            Amount: 125,
          })
        ).success,
      );
      await checkTotals({
        ...totals,
        NumberOfWonOpportunities: 1,
        AmountAllOpportunities: 125,
        AmountWonOpportunities: 125,
      });
      o.passed("python-totals", "campaigns");
    },
    () =>
      removeLeadFixtures(cleanup, "admin", async (object, id) => {
        assert.ok((await conn.sobject(object).destroy(id)).success);
      }),
  );
}
