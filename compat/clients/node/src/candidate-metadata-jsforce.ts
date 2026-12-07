import assert from "node:assert/strict";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
import { sharingUser } from "./candidate-sharing.ts";
import {
  deployAndWait,
  destroy,
  list,
  zipNames,
} from "./candidate-metadata-support.ts";
import { deployZip, wrap } from "./metadata-zip.ts";

const JS = "Compat_P35_Js__c";
const object = wrap(
  "CustomObject",
  `<deploymentStatus>Deployed</deploymentStatus><fields><fullName>Compat_P35_Note__c</fullName><label>Compat P35 Note</label><length>40</length><type>Text</type></fields><label>Compat P35 Js</label><nameField><label>Compat P35 Js Name</label><type>Text</type></nameField><pluralLabel>Compat P35 Js</pluralLabel><sharingModel>ReadWrite</sharingModel>`,
);

type Options = Parameters<typeof sharingUser>[1] & {
  passed: (id: string, group?: boolean | string) => void;
};

/** metadata/jsforce: raw result shapes from the SOAP calls, and a non-admin refused. */
export async function metadataJsforce(c: GateContext, o: Options) {
  const conn = o.admin;
  const zip = deployZip(
    { CustomObject: [JS] },
    { "objects/Compat_P35_Js__c.object": object },
  );
  const result = await deployAndWait(conn, zip);
  assert.equal(result.done, true);
  assert.equal(result.status, "Succeeded");
  assert.equal(result.success, true);
  assert.equal(Number(result.numberComponentErrors), 0);
  assert.ok(
    list(result.details?.componentSuccesses).some(
      (s) => s.fullName === JS && s.componentType === "CustomObject",
    ),
    "the object is a component success",
  );
  const again = await conn.metadata.checkDeployStatus(result.id, false);
  assert.equal(again.status, "Succeeded");

  const retrieved = await conn.metadata
    .retrieve({
      unpackaged: {
        types: [
          { name: "CustomObject", members: [JS] },
          { name: "Translations", members: ["*"] },
          { name: "ApexClass", members: ["*"] },
        ],
        version: "65.0",
      } as any,
    })
    .complete();
  assert.equal(retrieved.success, true);
  assert.equal(retrieved.status, "Succeeded");
  const names = list(retrieved.fileProperties).map((f) => f.fileName);
  assert.ok(names.includes("unpackaged/package.xml"));
  assert.ok(names.includes("unpackaged/objects/Compat_P35_Js__c.object"));
  const messages = list(retrieved.messages).map((m) => m.problem);
  assert.ok(
    messages.includes(
      "Entity type 'ApexClass' is not available in this organization",
    ),
  );
  assert.equal(
    messages.length,
    1,
    "an empty Translations wildcard adds no message",
  );
  const entries = zipNames(Buffer.from(retrieved.zipFile, "base64"));
  assert.ok(entries.includes("unpackaged/objects/Compat_P35_Js__c.object"));

  const described = await conn.metadata.describe("65.0");
  const types = list(described.metadataObjects).map((m) => m.xmlName);
  for (const type of ["CustomObject", "Layout", "Profile", "PermissionSet"])
    assert.ok(types.includes(type), type + " is described");
  const listed = list(
    await conn.metadata.list([{ type: "CustomObject" }], "65.0"),
  );
  assert.ok(
    listed.some(
      (f) =>
        f.fullName === JS && f.fileName === "objects/Compat_P35_Js__c.object",
    ),
  );

  // A user without Modify All Data is refused on every call.
  const user = await sharingUser(c, o, "metadata-standard");
  const refused = /INSUFFICIENT_ACCESS|Insufficient access/;
  await assert.rejects(user.conn.metadata.describe("65.0"), refused);
  await assert.rejects(
    user.conn.metadata.list([{ type: "CustomObject" }], "65.0"),
    refused,
  );
  await assert.rejects(
    Promise.resolve(user.conn.metadata.deploy(zip, { singlePackage: true })),
    refused,
  );
  await destroy(conn, { CustomObject: [JS] });
  o.passed("jsforce", "metadata");
}
