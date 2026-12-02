// Page-layout acceptance through unmodified JSforce; setup changes use the
// operator CLI, while both users read layouts under their own OAuth tokens.
import assert from "node:assert/strict";
import { writeFile, rm } from "node:fs/promises";
import { join } from "node:path";
import { Connection } from "jsforce";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
import type { Passed } from "./candidate-oauth-worker-clients.ts";
import { rawLogin } from "./candidate-oauth-worker-http.ts";
import {
  retainPrincipal,
  retainUser,
  type OwnerCommand,
} from "./candidate-oauth-worker-provision.ts";

export const layoutSteps = [
  "layouts/jsforce-seeded",
  "layouts/jsforce-profile-assignment",
];

type LayoutResponse = {
  layouts: {
    id: string;
    detailLayoutSections: { heading: string }[];
    editLayoutSections: { heading: string }[];
    relatedLists: { name: string }[];
  }[];
};

export function assertLayout(
  response: unknown,
  expected: {
    id: string;
    headings: string[];
    editHeadings?: string[];
    contacts?: boolean;
  },
) {
  const { layouts } = response as LayoutResponse;
  assert.equal(layouts.length, 1, "one resolved layout");
  const layout = layouts[0];
  assert.equal(layout.id, expected.id, "resolved layout ID");
  assert.deepEqual(
    layout.detailLayoutSections.map((s) => s.heading),
    expected.headings,
  );
  assert.deepEqual(
    layout.editLayoutSections.map((s) => s.heading),
    expected.editHeadings ?? expected.headings,
  );
  if (expected.contacts)
    assert.ok(
      layout.relatedLists.some((r) => r.name === "Contacts"),
      "Contacts related list",
    );
}

type Options = {
  admin: Connection;
  password: string;
  app: { client_id: string; client_secret: string };
  redirect: string;
  command: OwnerCommand;
  passed: Passed;
};

export async function layoutFlows(c: GateContext, o: Options) {
  const args = ["--tenant", c.tenants.first, "--object", "Account"];
  const cli = (verb: string, rest: string[] = []) =>
    o.command(["layout", verb, ...args, ...rest]);
  const name = ["--name", "Acceptance Layout"];
  const seeded = (await cli("list"))
    .split("\n")
    .map((line) => line.split("\t"))
    .find((row) => row[2] === "Account Layout")?.[0];
  assert.ok(seeded, "seeded Account Layout exists");
  const expected = {
    id: seeded,
    headings: ["Account Information", "Address Information"],
    editHeadings: [],
    contacts: true,
  };
  assertLayout(
    await o.admin.request({
      method: "GET",
      url: "/services/data/v65.0/sobjects/Account/describe/layouts",
    }),
    expected,
  );
  o.passed("jsforce-seeded", "layouts");

  const username = `p36-${c.runId}-layouts@example.invalid`;
  const id = await o.command(["user", "create"], {
    SALESCOMPEL_TENANT: c.tenants.first,
    SALESCOMPEL_USERNAME: username,
    SALESCOMPEL_PASSWORD: o.password,
    SALESCOMPEL_PROFILE: "Standard User",
    SALESCOMPEL_ROLE: "",
  });
  await retainPrincipal(c, "users", id);
  await retainUser(c, id, username, c.tenants.first);
  const token = await rawLogin(
    c,
    o.password,
    username,
    o.app.client_id,
    o.app.client_secret,
    o.redirect,
  );
  assert.ok(token.access_token, "Standard User login");
  const standard = new Connection({
    instanceUrl: c.url,
    accessToken: token.access_token as string,
    version: "65.0",
  });
  assertLayout(
    await standard.request({
      method: "GET",
      url: "/services/data/v65.0/sobjects/Account/describe/layouts",
    }),
    expected,
  );
  // CLI show/set round-trips the versioned body without a second fixture schema.
  const body = JSON.parse(await cli("show", ["--name", "Account Layout"]));
  body.detailSections[0].heading = "Acceptance Information";
  const file = join(c.scratch, "acceptance-layout.json");
  let created = false;
  try {
    await writeFile(file, JSON.stringify(body), { mode: 0o600, flag: "wx" });
    const layout = await cli("set", [...name, "--file", file]);
    created = true;
    assert.ok(layout && layout !== seeded, "distinct test layout ID");
    await cli("assign", [...name, "--profile", "Standard User"]);
    assertLayout(
      await standard.request({
        method: "GET",
        url: "/services/data/v65.0/sobjects/Account/describe/layouts",
      }),
      {
        id: layout,
        headings: ["Acceptance Information", "Address Information"],
        editHeadings: [],
        contacts: true,
      },
    );
    assertLayout(
      await o.admin.request({
        method: "GET",
        url: "/services/data/v65.0/sobjects/Account/describe/layouts",
      }),
      expected,
    );
  } finally {
    try {
      if (created) {
        await cli("assign", [
          "--name",
          "Account Layout",
          "--profile",
          "Standard User",
        ]);
        await cli("delete", name);
      }
    } finally {
      await rm(file, { force: true });
    }
  }
  assertLayout(
    await standard.request({
      method: "GET",
      url: "/services/data/v65.0/sobjects/Account/describe/layouts",
    }),
    expected,
  );
  o.passed("jsforce-profile-assignment", "layouts");
}
