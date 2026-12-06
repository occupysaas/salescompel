// Public-client proofs for products, prices and line items (Plan 39). The
// expected values and their evidence are in
// docs/compat/plan-39-products-price-books.md. Assertions are covered offline.
import assert from "node:assert/strict";
import type { Connection } from "jsforce";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
import {
  trackFixtureAttempt,
  type FixtureEvent,
} from "./candidate-acceptance-fixtures.ts";
import {
  assertRefusal,
  assertVisible,
  errorCode,
  pythonProbe,
} from "./candidate-opportunities.ts";
import { recordCli } from "./candidate-opportunity-cli.ts";
import { withOpportunityDiagnostics } from "./candidate-opportunity-diagnostics.ts";
import { sfAs } from "./candidate-permissions.ts";
import { sharingUser } from "./candidate-sharing.ts";

export const productSteps = [
  "products/jsforce-describe",
  "products/jsforce-prices",
  "products/jsforce-line-items",
  "products/python-amount",
  "products/cli-create",
  "products/refusals",
];
type Row = Record<string, any>;
type Journal = Pick<GateContext, "runId" | "fixtureJournal">;
/** What the JSforce proofs need. check names the proof that runs next. */
export interface ProductSession {
  c: Journal;
  admin: Connection;
  seller: Connection;
  name: string;
  check: (label: string) => void;
}
export interface Prices {
  product: string;
  standardBook: string;
  customBook: string;
  standardEntry: string;
  customEntry: string;
}

// Who sets each field: the client always, the client on create only, or the
// system.
const fieldRules: Record<string, Record<string, string[]>> = {
  Product2: {
    client: [
      "Name",
      "ProductCode",
      "Description",
      "IsActive",
      "Family",
      "StockKeepingUnit",
      "QuantityUnitOfMeasure",
    ],
  },
  Pricebook2: {
    client: ["Name", "Description", "IsActive"],
    system: ["IsStandard"],
  },
  PricebookEntry: {
    client: ["UnitPrice", "IsActive", "UseStandardPrice"],
    create: ["Pricebook2Id", "Product2Id"],
    system: ["Name", "ProductCode"],
  },
  OpportunityLineItem: {
    client: [
      "Quantity",
      "UnitPrice",
      "TotalPrice",
      "Discount",
      "ServiceDate",
      "Description",
      "SortOrder",
    ],
    create: ["OpportunityId", "PricebookEntryId"],
    system: ["Product2Id", "ProductCode", "Name", "ListPrice"],
  },
  Opportunity: {
    client: ["Amount", "Pricebook2Id"],
    system: ["HasOpportunityLineItem"],
  },
};
export const productObjects = Object.keys(fieldRules);

/** Compares the expected fields of a row and ignores its others. */
export function assertFields(row: Row, expected: Row) {
  for (const [name, value] of Object.entries(expected))
    assert.equal(row[name], value, name);
}
export function assertProductDescribe(
  object: string,
  describe: { fields: Row[] },
) {
  for (const [rule, names] of Object.entries(fieldRules[object]!))
    for (const name of names) {
      const field = describe.fields.find((f) => f.name === name);
      assert.ok(field, `${object}.${name}`);
      assertFields(field, {
        createable: rule !== "system",
        updateable: rule === "client",
      });
    }
}

export const productEvent = (
  c: Journal,
  tag: string,
  object: string,
  name: string,
): FixtureEvent => ({
  schemaVersion: 1,
  runId: c.runId,
  operationId: `p39-${tag}`,
  principal: "admin",
  object,
  names: [name],
  kind: "intent",
});
// Entries and line items are not journaled: they go with their product and
// their opportunity, and cleanup checks that.
async function create(conn: Connection, object: string, data: Row) {
  const row = await conn.sobject(object).create(data);
  assert.ok(row.success && row.id);
  return row.id!;
}
async function createFixtureRecord(
  s: ProductSession,
  conn: Connection,
  tag: string,
  object: string,
  data: Row & { Name: string },
) {
  const row = await trackFixtureAttempt(
    s.c.fixtureJournal,
    productEvent(s.c, tag, object, data.Name),
    () => conn.sobject(object).create(data),
  );
  assert.ok(row.success && row.id);
  return row.id!;
}
async function update(conn: Connection, object: string, id: string, data: Row) {
  assert.ok((await conn.sobject(object).update({ Id: id, ...data })).success);
}

export async function proveDescribe(s: ProductSession) {
  for (const object of productObjects) {
    s.check("describe-" + object);
    assertProductDescribe(object, await s.admin.sobject(object).describe());
  }
}

/** A product that costs 100 in the standard and 90 in a custom price book. */
export async function provePrices(s: ProductSession): Promise<Prices> {
  s.check("one-active-standard-price-book");
  const books = await s.admin.query<Row>(
    "SELECT Id, IsActive FROM Pricebook2 WHERE IsStandard = true",
  );
  assert.equal(books.totalSize, 1);
  assertFields(books.records[0]!, { IsActive: true });
  const standardBook = books.records[0]!.Id as string;
  s.check("create-product-and-price-book");
  const product = await createFixtureRecord(s, s.admin, "product", "Product2", {
    Name: s.name + " product",
    ProductCode: "P39",
    IsActive: true,
  });
  const customBook = await createFixtureRecord(
    s,
    s.admin,
    "pricebook",
    "Pricebook2",
    { Name: s.name + " price book", IsActive: true },
  );
  const entry = (book: string, price: number) => ({
    Pricebook2Id: book,
    Product2Id: product,
    UnitPrice: price,
    IsActive: true,
  });
  s.check("custom-price-needs-standard-price");
  assertRefusal(
    await errorCode(create(s.admin, "PricebookEntry", entry(customBook, 90))),
    "STANDARD_PRICE_NOT_DEFINED",
  );
  s.check("standard-then-custom-price");
  const standardEntry = await create(
    s.admin,
    "PricebookEntry",
    entry(standardBook, 100),
  );
  const customEntry = await create(
    s.admin,
    "PricebookEntry",
    entry(customBook, 90),
  );
  assertFields(await s.seller.sobject("PricebookEntry").retrieve(customEntry), {
    Name: s.name + " product",
    ProductCode: "P39",
    UnitPrice: 90,
    UseStandardPrice: false,
  });
  s.check("one-price-per-price-book");
  assertRefusal(
    await errorCode(create(s.admin, "PricebookEntry", entry(customBook, 80))),
    "DUPLICATE_VALUE",
  );
  return { product, standardBook, customBook, standardEntry, customEntry };
}

/** An opportunity with one line: quantity 2, price 90, 10 percent off. */
export async function proveLineItems(s: ProductSession, p: Prices) {
  s.check("create-opportunity");
  const opportunity = await createFixtureRecord(
    s,
    s.seller,
    "opportunity",
    "Opportunity",
    { Name: s.name, CloseDate: "2026-12-31", StageName: "Qualify" },
  );
  const deal = () => s.seller.sobject("Opportunity").retrieve(opportunity);
  s.check("create-line");
  const line = await create(s.seller, "OpportunityLineItem", {
    OpportunityId: opportunity,
    PricebookEntryId: p.customEntry,
    Quantity: 2,
    UnitPrice: 90,
    Discount: 10,
  });
  const stored = () => s.seller.sobject("OpportunityLineItem").retrieve(line);
  assertFields(await stored(), {
    Name: `${s.name} ${s.name} product`,
    ProductCode: "P39",
    Product2Id: p.product,
    ListPrice: 90,
    TotalPrice: 162,
  });
  s.check("line-sets-amount-and-price-book");
  assertFields(await deal(), {
    Amount: 162,
    HasOpportunityLineItem: true,
    Pricebook2Id: p.customBook,
  });
  s.check("quantity-alone-holds-total");
  await update(s.seller, "OpportunityLineItem", line, { Quantity: 4 });
  assertFields(await stored(), { UnitPrice: 45, TotalPrice: 162 });
  s.check("sent-amount-is-ignored");
  await update(s.seller, "Opportunity", opportunity, { Amount: 1 });
  assertFields(await deal(), { Amount: 162 });
  s.check("price-change-reaches-list-price-only");
  await update(s.admin, "PricebookEntry", p.customEntry, { UnitPrice: 95 });
  assertFields(await stored(), { ListPrice: 95, UnitPrice: 45 });
  return { opportunity, line };
}

export async function proveRefusals(
  s: ProductSession,
  p: Prices,
  opportunity: string,
  lines: string[],
) {
  const refuse = async (
    label: string,
    attempt: Promise<unknown>,
    code: string,
  ) => {
    s.check(label);
    assertRefusal(await errorCode(attempt), code);
  };
  const line = (data: Row) =>
    create(s.seller, "OpportunityLineItem", {
      OpportunityId: opportunity,
      PricebookEntryId: p.customEntry,
      Quantity: 1,
      ...data,
    });
  const integrity = "FIELD_INTEGRITY_EXCEPTION";
  await refuse("both-prices", line({ UnitPrice: 1, TotalPrice: 1 }), integrity);
  await refuse("no-price", line({}), "REQUIRED_FIELD_MISSING");
  await refuse(
    "entry-of-another-price-book",
    line({ PricebookEntryId: p.standardEntry, UnitPrice: 1 }),
    integrity,
  );
  await refuse(
    "quantity-and-discount-without-price",
    update(s.seller, "OpportunityLineItem", lines[0]!, {
      Quantity: 5,
      Discount: 20,
    }),
    integrity,
  );
  await refuse(
    "price-book-change-with-lines",
    update(s.seller, "Opportunity", opportunity, {
      Pricebook2Id: p.standardBook,
    }),
    integrity,
  );
  for (const [label, object, id] of [
    ["delete-used-price", "PricebookEntry", p.customEntry],
    ["delete-used-product", "Product2", p.product],
    ["delete-used-price-book", "Pricebook2", p.customBook],
    ["delete-standard-price-book", "Pricebook2", p.standardBook],
  ] as const)
    await refuse(label, s.admin.sobject(object).destroy(id), "DELETE_FAILED");
  await refuse(
    "seller-cannot-change-a-product",
    update(s.seller, "Product2", p.product, { Name: "changed" }),
    "INSUFFICIENT_ACCESS_OR_READONLY",
  );
  s.check("nothing-changed");
  const deal = () => s.seller.sobject("Opportunity").retrieve(opportunity);
  assertFields(await deal(), { Amount: 261.99, Pricebook2Id: p.customBook });
  s.check("amount-after-deleted-lines");
  for (const [id, amount, left] of [
    [lines[0]!, 99.99, true],
    [lines[1]!, 99.99, false],
  ] as const) {
    assert.ok(
      (await s.seller.sobject("OpportunityLineItem").destroy(id)).success,
    );
    assertFields(await deal(), {
      Amount: amount,
      HasOpportunityLineItem: left,
    });
  }
}

export async function productFlows(
  c: GateContext,
  o: Parameters<typeof sharingUser>[1] & { sfEnv: NodeJS.ProcessEnv },
) {
  const context = { step: "jsforce-describe", check: "provision-seller" };
  return withOpportunityDiagnostics(
    context,
    async () => {
      const seller = await sharingUser(c, o, "product-seller");
      const s: ProductSession = {
        c,
        admin: o.admin,
        seller: seller.conn,
        name: `p39-${c.runId}`,
        check: (label) => {
          context.check = label;
        },
      };
      const step = async <T>(id: string, perform: () => Promise<T>) => {
        context.step = id;
        const result = await perform();
        o.passed(id, "products");
        return result;
      };
      await step("jsforce-describe", () => proveDescribe(s));
      const prices = await step("jsforce-prices", () => provePrices(s));
      const { opportunity, line } = await step("jsforce-line-items", () =>
        proveLineItems(s, prices),
      );
      const second = await step("python-amount", async () => {
        s.check("create-line-from-total");
        const created = await pythonProbe(c, seller.token, "--record-create", {
          COMPAT_PROBE_OBJECT: "OpportunityLineItem",
          COMPAT_PROBE_BODY: JSON.stringify({
            OpportunityId: opportunity,
            PricebookEntryId: prices.customEntry,
            Quantity: 3,
            TotalPrice: 99.99,
          }),
        });
        assert.equal(created.success, true);
        s.check("query-line-and-amount");
        const rows = await pythonProbe(
          c,
          seller.token,
          "--opportunities-query",
          {
            COMPAT_PROBE_QUERY: `SELECT Id, UnitPrice, TotalPrice, Opportunity.Amount FROM OpportunityLineItem WHERE Id = '${created.id}'`,
          },
        );
        assertVisible(
          rows as Parameters<typeof assertVisible>[0],
          created.id,
          true,
        );
        assertFields(rows.records[0], { UnitPrice: 33.33, TotalPrice: 99.99 });
        assertFields(rows.records[0].Opportunity, { Amount: 261.99 });
        return created.id as string;
      });
      await step("cli-create", async () => {
        s.check("login-access-token");
        assert.ok(o.admin.accessToken);
        const env = { ...o.sfEnv, SF_ACCESS_TOKEN: o.admin.accessToken };
        const sf = await recordCli(
          (args) =>
            sfAs(c, env, args, {
              prefix: "Product",
              stage: context.step,
              check: context.check,
            }),
          "p39-admin-" + c.runId,
          c.url,
        );
        s.check("create-record");
        const name = s.name + " cli";
        const cli = await trackFixtureAttempt(
          c.fixtureJournal,
          productEvent(c, "cli", "Product2", name),
          () =>
            sf.create(
              "Product2",
              `Name='${name}' ProductCode=P39-CLI IsActive=true`,
            ),
        );
        assert.ok(cli.success && cli.id);
        s.check("query-round-trip");
        const rows = await sf.query(
          `SELECT Id, Name, ProductCode, IsActive FROM Product2 WHERE Id = '${cli.id}'`,
        );
        assertVisible(rows, cli.id, true);
        assertFields(rows.records[0]!, {
          Name: name,
          ProductCode: "P39-CLI",
          IsActive: true,
        });
      });
      await step("refusals", () =>
        proveRefusals(s, prices, opportunity, [line, second]),
      );
    },
    console.error,
    "Product",
  );
}
