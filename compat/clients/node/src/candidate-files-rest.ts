// Plan 45 acceptance: base64 create of an Attachment and a ContentVersion, a
// query and a download of both bodies, with JSforce and simple-salesforce.
import assert from "node:assert/strict";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
import type { Passed } from "./candidate-oauth-worker-clients.ts";
import { pythonProbe } from "./candidate-opportunities.ts";
import {
  blobBytes,
  type Expected,
  type LoadTenant,
  type Row,
} from "./candidate-load-support.ts";

export const filesRestSteps = ["import/files-rest"];

export async function filesRestFlows(
  c: GateContext,
  t: LoadTenant,
  e: Expected,
  passed: Passed,
) {
  const parent = e.accounts[0].id;
  const data = Buffer.from(
    Array.from({ length: 2048 }, (_, i) => (i * 7) % 256),
  );
  const encoded = data.toString("base64");

  // JSforce: create, query, download, compare.
  const attachment = await t.conn.sobject("Attachment").create({
    ParentId: parent,
    Name: "jsforce-attachment.bin",
    ContentType: "application/octet-stream",
    Body: encoded,
  });
  assert.ok(attachment.success, "attachment create");
  const version = await t.conn.sobject("ContentVersion").create({
    Title: "JSforce version",
    PathOnClient: "jsforce-version.bin",
    VersionData: encoded,
  });
  assert.ok(version.success, "content version create");
  const rows = (
    await t.conn.query<Row>(
      `SELECT Id, ParentId, BodyLength FROM Attachment WHERE Id = '${attachment.id}'`,
    )
  ).records;
  assert.equal(rows.length, 1);
  assert.equal(rows[0].ParentId, parent);
  assert.equal(Number(rows[0].BodyLength), data.length);
  const versions = (
    await t.conn.query<Row>(
      `SELECT Id, ContentDocumentId, ContentSize FROM ContentVersion WHERE Id = '${version.id}'`,
    )
  ).records;
  assert.equal(versions.length, 1);
  assert.ok(versions[0].ContentDocumentId, "a new version has a document");
  assert.equal(Number(versions[0].ContentSize), data.length);
  assert.ok(
    data.equals(await blobBytes(t, "Attachment", attachment.id, "Body")),
    "attachment bytes",
  );
  assert.ok(
    data.equals(
      await blobBytes(t, "ContentVersion", version.id, "VersionData"),
    ),
    "version bytes",
  );

  // simple-salesforce: the probe prints booleans only.
  const python = await pythonProbe(c, t.token, "--files-rest", {
    COMPAT_PROBE_BODY: JSON.stringify({ parent }),
  });
  assert.equal(
    python.error,
    undefined,
    `python files probe: ${python.error} ${python.status}`,
  );
  assert.deepEqual(
    {
      queried: python.queried,
      attachment: python.attachmentSame,
      version: python.versionSame,
    },
    { queried: true, attachment: true, version: true },
    "python files round trip",
  );
  passed("files-rest", "import");
}
