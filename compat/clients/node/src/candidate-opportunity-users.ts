// OAuth users for sharing proofs; provisioning stays on the operator interface.
import assert from "node:assert/strict";
import { Connection } from "jsforce";
import type { GateContext } from "./candidate-acceptance-preflight.ts";
import { rawLogin } from "./candidate-oauth-worker-http.ts";
import {
  retainPrincipal,
  retainUser,
  type OwnerCommand,
} from "./candidate-oauth-worker-provision.ts";

export type OpportunityOptions = {
  admin: Connection;
  password: string;
  app: { client_id: string; client_secret: string };
  redirect: string;
  command: OwnerCommand;
};

export async function opportunityUser(
  c: GateContext,
  o: OpportunityOptions,
  tag: string,
) {
  const username = `p38-${c.runId}-${tag}@example.invalid`;
  const id = await o.command(["user", "create"], {
    SALESCOMPEL_TENANT: c.tenants.first,
    SALESCOMPEL_USERNAME: username,
    SALESCOMPEL_PASSWORD: o.password,
    SALESCOMPEL_PROFILE: "Standard User",
    SALESCOMPEL_ROLE: "",
  });
  await retainPrincipal(c, "users", id);
  await retainUser(c, id, username, c.tenants.first);
  const login = await rawLogin(
    c,
    o.password,
    username,
    o.app.client_id,
    o.app.client_secret,
    o.redirect,
  );
  assert.ok(login.access_token);
  return {
    id,
    token: login.access_token as string,
    conn: new Connection({
      instanceUrl: c.url,
      accessToken: login.access_token as string,
      version: "65.0",
    }),
  };
}
