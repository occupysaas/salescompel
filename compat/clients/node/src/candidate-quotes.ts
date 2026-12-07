import assert from "node:assert/strict";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
import type { sharingUser } from "./candidate-sharing.ts";
import {
  removeLeadFixtures,
  type LeadFixtures,
} from "./candidate-leads-cleanup.ts";
import { withReportCleanup } from "./candidate-reports-assertions.ts";
import { assertFields } from "./candidate-products.ts";
import { recordCli } from "./candidate-opportunity-cli.ts";
import { pythonProbe } from "./candidate-opportunities.ts";
import { sfAs } from "./candidate-permissions.ts";

export async function quoteFlows(
  c: GateContext,
  o: Parameters<typeof sharingUser>[1] & { sfEnv: NodeJS.ProcessEnv },
) {
  const conn = o.admin,
    name = "p53-" + c.runId;
  const cleanup: LeadFixtures = [];
  const create = async (
    object: string,
    fields: Record<string, unknown>,
    track = true,
  ) => {
    const row = await conn.sobject(object).create(fields);
    assert.ok(row.success && row.id);
    if (track) cleanup.push([object, row.id]);
    return row.id;
  };
  await withReportCleanup(
    async () => {
      const books = await conn.query<{ Id: string }>(
        "SELECT Id FROM Pricebook2 WHERE IsStandard = true",
      );
      assert.equal(books.records.length, 1);
      const product = await create("Product2", { Name: name, IsActive: true });
      const entry = await create("PricebookEntry", {
        Product2Id: product,
        Pricebook2Id: books.records[0]!.Id,
        UnitPrice: 100,
        IsActive: true,
      });
      const opportunity = await create("Opportunity", {
        Name: name,
        StageName: "Qualify",
        CloseDate: "2026-12-31",
      });
      // Lines belong to their parents. Start Sync replaces the original opportunity line.
      const originalLine = await create(
        "OpportunityLineItem",
        {
          OpportunityId: opportunity,
          PricebookEntryId: entry,
          Quantity: 1,
          UnitPrice: 100,
        },
        false,
      );
      const quote = await create("Quote", {
        Name: name,
        OpportunityId: opportunity,
        Tax: 5,
        ShippingHandling: 2,
      });
      assert.equal(
        (
          await conn.query(
            `SELECT Id FROM QuoteLineItem WHERE QuoteId = '${quote}'`,
          )
        ).totalSize,
        0,
      );
      const fields = {
        UnitPrice: 80,
        Discount: 10,
        ServiceDate: "2026-12-31",
        SortOrder: 1,
      };
      const quoteLine = await create(
        "QuoteLineItem",
        { QuoteId: quote, PricebookEntryId: entry, Quantity: 1, ...fields },
        false,
      );
      const quoteLines = conn.sobject("QuoteLineItem");
      assertFields(await quoteLines.retrieve(quoteLine), { TotalPrice: 72 });
      assert.ok(
        (await quoteLines.update({ Id: quoteLine, Quantity: 2 })).success,
      );
      assertFields(await quoteLines.retrieve(quoteLine), {
        Quantity: 2,
        UnitPrice: 80,
        Subtotal: 160,
        TotalPrice: 144,
      });
      assertFields(await conn.sobject("Quote").retrieve(quote), {
        LineItemCount: 1,
        Subtotal: 160,
        Discount: 10,
        TotalPrice: 144,
        GrandTotal: 151,
      });
      o.passed("jsforce-lines", "quotes");

      const token = conn.accessToken;
      assert.ok(token);
      const run = (args: string[]) =>
        sfAs(c, { ...o.sfEnv, SF_ACCESS_TOKEN: token }, args, {
          prefix: "Quote",
          stage: "cli-sync",
          check: args.slice(0, 3).join("-"),
        });
      const cli = await recordCli(run, name, c.url);
      const update = await run([
        "data",
        "update",
        "record",
        "--target-org",
        name,
        "--api-version",
        "65.0",
        "-s",
        "Opportunity",
        "--record-id",
        opportunity,
        "--values",
        `SyncedQuoteId=${quote}`,
      ]);
      assert.equal(update.exit, 0);
      const lines = await cli.query(
        `SELECT Id,PricebookEntryId,Quantity,UnitPrice,Discount,ServiceDate,SortOrder,TotalPrice FROM OpportunityLineItem WHERE OpportunityId = '${opportunity}'`,
      );
      assert.equal(lines.totalSize, 1);
      const mirror = lines.records[0]!;
      assert.notEqual(mirror.Id, originalLine);
      assertFields(mirror, {
        Quantity: 2,
        PricebookEntryId: entry,
        ...fields,
        TotalPrice: 144,
      });
      assertFields(
        (
          await cli.query(
            `SELECT Amount,SyncedQuoteId FROM Opportunity WHERE Id = '${opportunity}'`,
          )
        ).records[0]!,
        { Amount: 144, SyncedQuoteId: quote },
      );
      o.passed("cli-sync", "quotes");

      const result = await pythonProbe(c, token, "--quotes-mirror", {
        COMPAT_PROBE_BODY: JSON.stringify({
          opportunityLine: mirror.Id,
          quoteLine,
          quote,
          opportunity,
        }),
      });
      assertFields(result.line, {
        OpportunityLineItemId: mirror.Id,
        Quantity: 3,
        UnitPrice: 50,
        Discount: 20,
        ServiceDate: "2027-01-15",
        SortOrder: 2,
        Subtotal: 150,
        TotalPrice: 120,
      });
      assertFields(result.quote, {
        IsSyncing: true,
        LineItemCount: 1,
        Subtotal: 150,
        TotalPrice: 120,
        GrandTotal: 127,
      });
      assert.equal(result.isSyncing, false);
      assert.equal(result.syncedQuote, null);
      o.passed("python-mirror", "quotes");
    },
    () =>
      removeLeadFixtures(cleanup, "admin", async (object, id) => {
        assert.ok((await conn.sobject(object).destroy(id)).success);
      }),
  );
}
