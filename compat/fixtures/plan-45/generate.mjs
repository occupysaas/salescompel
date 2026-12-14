// Generates the Plan 45 load fixtures: `clean/` and `second-export/` (Data
// Export layout), `users.csv`, `refusals/` and `expected.json`. Everything is
// synthetic and deterministic; run `node compat/fixtures/plan-45/generate.mjs`
// to rebuild and commit the output. No org ID, host, username or token
// appears: usernames use the reserved example.invalid domain.
import { createHash } from "node:crypto";
import { mkdirSync, rmSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));

// Salesforce's 15 to 18 character ID checksum.
function sfID(base) {
  const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZ012345";
  let suffix = "";
  for (let chunk = 0; chunk < 3; chunk++) {
    let bits = 0;
    for (let i = 0; i < 5; i++) {
      const c = base[chunk * 5 + i];
      if (c >= "A" && c <= "Z") bits |= 1 << i;
    }
    suffix += alphabet[bits];
  }
  return base + suffix;
}
const base15 = (prefix, tag, n) =>
  prefix + tag + String(n).padStart(10, "0");
const id18 = (prefix, tag, n) => sfID(base15(prefix, tag, n));
const id15 = (prefix, tag, n) => base15(prefix, tag, n);

function csv(header, rows) {
  const cell = (v) => {
    const s = v === undefined || v === null ? "" : String(v);
    return /[",\n\r]/.test(s) ? '"' + s.replaceAll('"', '""') + '"' : s;
  };
  return [header, ...rows].map((r) => r.map(cell).join(",")).join("\n") + "\n";
}

// Deterministic bytes: SHA-256 blocks chained from a label.
function bytes(label, length) {
  const out = [];
  let block = createHash("sha256").update(label).digest();
  let n = 0;
  while (n < length) {
    out.push(block);
    n += block.length;
    block = createHash("sha256").update(block).digest();
  }
  return Buffer.concat(out).subarray(0, length);
}
const sha256 = (b) => createHash("sha256").update(b).digest("hex");

// Dates: a fixed base plus an offset, in the export's own format.
const date = (days, seconds = 0) =>
  new Date(Date.UTC(2021, 0, 4, 9, 30, 0) + days * 86400000 + seconds * 1000)
    .toISOString();

const users = {
  seller: id18("005", "US", 1),
  leaver: id18("005", "US", 2), // inactive in the source
  ghost: id18("005", "US", 3), // owns records, absent from User.csv
};

function build(extraAccount) {
  const files = {};
  const expected = {};

  files["User.csv"] = csv(
    ["Id", "Username", "FirstName", "LastName", "Email", "Alias", "IsActive"],
    [
      [users.seller, "fixture.seller@example.invalid", "Sam", "Seller", "fixture.seller@example.invalid", "sseller", "true"],
      [users.leaver, "fixture.leaver@example.invalid", "Lee", "Leaver", "fixture.leaver@example.invalid", "lleaver", "false"],
    ],
  );

  // Accounts are flat here; the hierarchy below is built with
  // Campaign.ParentId. (The fixture predates Account.ParentId, Plan 57.)
  const accounts = [];
  const accountCount = 40 + (extraAccount ? 1 : 0);
  for (let i = 1; i <= accountCount; i++) {
    const owner = i % 5 === 0 ? users.ghost : i % 3 === 0 ? users.leaver : users.seller;
    accounts.push({
      id: id18("001", "AC", i),
      id15: id15("001", "AC", i),
      name: `Fixture Account ${String(i).padStart(3, "0")}`,
      owner,
      created: date(i, i),
      modified: date(i + 30, i),
    });
  }
  files["Account.csv"] = csv(
    ["Id", "Name", "Industry", "OwnerId", "CreatedDate", "CreatedById", "LastModifiedDate", "LastModifiedById"],
    accounts.map((a, i) => [a.id, a.name, i % 2 ? "Energy" : "Retail", a.owner, a.created, users.seller, a.modified, users.seller]),
  );
  expected.accounts = accounts.slice(0, 40).map((a) => ({ id: a.id, name: a.name, owner: a.owner, created: a.created }));
  expected.extraAccount = extraAccount ? accounts[40].id : null;

  const contacts = [];
  for (let i = 1; i <= 1000; i++) {
    const a = accounts[(i - 1) % 40];
    contacts.push([
      id18("003", "CO", i), a.id15, "Contact", `Fixture${String(i).padStart(4, "0")}`,
      `contact${i}@example.invalid`, users.seller, date(i % 200, i), users.seller, date(i % 200 + 5, i), users.seller,
    ]);
  }
  files["Contact.csv"] = csv(
    ["Id", "AccountId", "FirstName", "LastName", "Email", "OwnerId", "CreatedDate", "CreatedById", "LastModifiedDate", "LastModifiedById"],
    contacts,
  );

  expected.contact = { id: contacts[0][0], account: accounts[0].id };

  // Pricebook and products.
  const std = id18("01s", "PB", 1);
  const products = [id18("01t", "PR", 1), id18("01t", "PR", 2)];
  const entries = [id18("01u", "PE", 1), id18("01u", "PE", 2)];
  files["Pricebook2.csv"] = csv(["Id", "Name", "IsActive", "IsStandard"], [[std, "Standard Price Book", "true", "true"]]);
  files["Product2.csv"] = csv(["Id", "Name", "IsActive"], products.map((p, i) => [p, `Fixture Product ${i + 1}`, "true"]));
  files["PricebookEntry.csv"] = csv(
    ["Id", "Pricebook2Id", "Product2Id", "UnitPrice", "IsActive"],
    entries.map((e, i) => [e, std, products[i], i === 0 ? "100" : "40", "true"]),
  );

  // Opportunities: the first ten carry two line items and two history rows.
  const opps = [], lines = [], history = [];
  expected.opportunities = [];
  for (let i = 1; i <= 30; i++) {
    const oid = id18("006", "OP", i);
    const a = accounts[(i - 1) % 40];
    let amount = 1000 + i;
    if (i <= 10) {
      const q1 = i, q2 = 2;
      lines.push([id18("00k", "LI", i * 2 - 1), oid, entries[0], q1, 100, q1 * 100]);
      lines.push([id18("00k", "LI", i * 2), oid, entries[1], q2, 40, q2 * 40]);
      amount = q1 * 100 + q2 * 40;
      history.push([id18("008", "OH", i * 2 - 1), oid, "Prospecting", amount - 50, "2021-12-31", 10, "Pipeline", date(i, 10), users.seller]);
      history.push([id18("008", "OH", i * 2), oid, "Qualification", amount, "2021-12-31", 20, "Pipeline", date(i + 1, 10), users.seller]);
    }
    opps.push([oid, a.id, `Fixture Opportunity ${String(i).padStart(2, "0")}`, "Qualification", "2021-12-31", amount, i <= 10 ? std : "", users.seller, date(i, 5), users.seller]);
    expected.opportunities.push({ id: oid, amount, lines: i <= 10 ? 2 : 0 });
  }
  files["Opportunity.csv"] = csv(
    ["Id", "AccountId", "Name", "StageName", "CloseDate", "Amount", "Pricebook2Id", "OwnerId", "CreatedDate", "CreatedById"],
    opps,
  );
  // Like a real export, each line has UnitPrice and TotalPrice; the load keeps
  // the UnitPrice and computes the total.
  files["OpportunityLineItem.csv"] = csv(["Id", "OpportunityId", "PricebookEntryId", "Quantity", "UnitPrice", "TotalPrice"], lines);
  files["OpportunityHistory.csv"] = csv(
    ["Id", "OpportunityId", "StageName", "Amount", "CloseDate", "Probability", "ForecastCategory", "CreatedDate", "CreatedById"],
    history,
  );

  // Campaigns: a three-level hierarchy, the leaf listed first so its
  // parent is not yet loaded when its row is read (resolved in the
  // references pass). Two custom member statuses on the leaf only.
  const root = id18("701", "CP", 1), mid = id18("701", "CP", 2), leaf = id18("701", "CP", 3);
  files["Campaign.csv"] = csv(
    ["Id", "Name", "ParentId", "Status", "OwnerId", "CreatedDate"],
    [
      [leaf, "Fixture Leaf Campaign", mid, "Planned", users.seller, date(3)],
      [root, "Fixture Root Campaign", "", "Planned", users.seller, date(1)],
      [mid, "Fixture Mid Campaign", root, "Planned", users.seller, date(2)],
    ],
  );
  files["CampaignMemberStatus.csv"] = csv(
    ["Id", "CampaignId", "Label", "IsDefault", "HasResponded"],
    [
      [id18("01Y", "MS", 1), leaf, "Invited", "true", "false"],
      [id18("01Y", "MS", 2), leaf, "Attended", "false", "true"],
    ],
  );
  const members = [];
  for (let i = 1; i <= 20; i++) {
    members.push([id18("00v", "CM", i), leaf, id18("003", "CO", i), i % 2 ? "Invited" : "Attended", date(i)]);
  }
  files["CampaignMember.csv"] = csv(["Id", "CampaignId", "ContactId", "Status", "CreatedDate"], members);
  expected.campaigns = { root, mid, leaf, leafStatuses: ["Attended", "Invited"], members: 20 };

  // Custom object with the source prefix a0X.
  const widgets = [];
  for (let i = 1; i <= 5; i++) widgets.push([id18("a0X", "WG", i), `Fixture Widget ${i}`, `note ${i}`, users.seller, date(i)]);
  files["Widget__c.csv"] = csv(["Id", "Name", "Notes__c", "OwnerId", "CreatedDate"], widgets);
  expected.widgets = widgets.map((w) => w[0]);

  // Files. Two attachments with identical bytes, a document with two
  // versions, an enhanced note, and links.
  const binaries = {};
  const sameBytes = bytes("attachment", 3000);
  const attachments = [
    [id18("00P", "AT", 1), accounts[0].id, "datasheet-a.bin", "application/octet-stream", sameBytes.length, users.seller, date(7)],
    [id18("00P", "AT", 2), accounts[1].id, "datasheet-b.bin", "application/octet-stream", sameBytes.length, users.seller, date(8)],
  ];
  for (const a of attachments) binaries[`Attachments/${a[0]}`] = sameBytes;
  files["Attachment.csv"] = csv(["Id", "ParentId", "Name", "ContentType", "BodyLength", "OwnerId", "CreatedDate"], attachments);

  const doc1 = id18("069", "DC", 1), doc2 = id18("069", "DC", 2);
  const v1 = id18("068", "CV", 1), v2 = id18("068", "CV", 2), v3 = id18("068", "CV", 3);
  const v1Bytes = bytes("version-one", 5000), v2Bytes = bytes("version-two", 7000);
  const noteBytes = Buffer.from("<p>Call notes: synthetic fixture text.</p>");
  binaries[`ContentVersion/${v1}`] = v1Bytes;
  binaries[`ContentVersion/${v2}`] = v2Bytes;
  binaries[`ContentVersion/${v3}`] = noteBytes;
  files["ContentDocument.csv"] = csv(["Id", "Title", "OwnerId", "CreatedDate"], [[doc1, "Quarterly report", users.seller, date(9)], [doc2, "Call notes", users.seller, date(11)]]);
  files["ContentVersion.csv"] = csv(
    ["Id", "ContentDocumentId", "VersionNumber", "Title", "PathOnClient", "IsLatest", "OwnerId", "CreatedDate"],
    [
      [v1, doc1, 1, "Quarterly report", "report.pdf", "false", users.seller, date(9)],
      [v2, doc1, 2, "Quarterly report", "report.pdf", "true", users.seller, date(10)],
      [v3, doc2, 1, "Call notes", "Call notes.snote", "true", users.seller, date(11)],
    ],
  );
  const links = [
    [id18("06A", "CL", 1), doc1, accounts[0].id, "V", "AllUsers"],
    [id18("06A", "CL", 2), doc1, id18("003", "CO", 1), "V", "AllUsers"],
    [id18("06A", "CL", 3), doc2, accounts[2].id, "V", "AllUsers"],
  ];
  files["ContentDocumentLink.csv"] = csv(["Id", "ContentDocumentId", "LinkedEntityId", "ShareType", "Visibility"], links);
  expected.files = {
    attachments: attachments.map((a) => a[0]),
    attachmentSha256: sha256(sameBytes),
    document: doc1,
    latestVersion: v2,
    latestVersionSha256: sha256(v2Bytes),
    firstVersion: v1,
    firstVersionSha256: sha256(v1Bytes),
    note: v3,
    noteSha256: sha256(noteBytes),
    documents: 2, versions: 3, links: links.length,
  };

  expected.users = { seller: users.seller, leaver: users.leaver, ghost: users.ghost };
  expected.counts = {
    Account: accountCount, Contact: 1000, Opportunity: 30, OpportunityLineItem: lines.length,
    OpportunityHistory: history.length, Campaign: 3, CampaignMember: 20, CampaignMemberStatus: 2,
    Widget__c: 5, Attachment: 2, ContentVersion: 3, ContentDocument: 2, ContentDocumentLink: 3,
  };
  return { files, binaries, expected };
}

function write(dir, { files, binaries }) {
  rmSync(dir, { recursive: true, force: true });
  mkdirSync(dir, { recursive: true });
  for (const [name, text] of Object.entries(files)) writeFileSync(join(dir, name), text);
  for (const [name, data] of Object.entries(binaries)) {
    mkdirSync(join(dir, dirname(name)), { recursive: true });
    writeFileSync(join(dir, name), data);
  }
}

const clean = build(false);
write(join(here, "clean"), clean);
write(join(here, "second-export"), build(true));
writeFileSync(
  join(here, "users.csv"),
  csv(["SourceUserId", "Target"], [[users.seller, "create"], [users.leaver, "create"]]),
);
writeFileSync(join(here, "expected.json"), JSON.stringify(clean.expected, null, 2) + "\n");

// Refusal inputs: tiny exports.
const refusals = join(here, "refusals");
rmSync(refusals, { recursive: true, force: true });
mkdirSync(join(refusals, "invalid"), { recursive: true });
mkdirSync(join(refusals, "blocked"), { recursive: true });
// An unbalanced quote makes the CSV unreadable: verdict invalid, exit 3.
writeFileSync(join(refusals, "invalid", "Account.csv"), 'Id,Name\n' + id18("001", "RF", 1) + ',"Unclosed\n');
// Account has no TickerSymbol in SalesCompel: a blocker, exit 2. (It was
// ParentId until Plan 57 added the account hierarchy.)
writeFileSync(
  join(refusals, "blocked", "Account.csv"),
  csv(["Id", "Name", "TickerSymbol"], [[id18("001", "RF", 2), "Blocked Account", "BLK"]]),
);
