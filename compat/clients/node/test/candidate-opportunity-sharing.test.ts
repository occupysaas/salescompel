import test from "node:test";
import assert from "node:assert/strict";

for (const failure of [
  "none",
  "Account=None",
  "Opportunity=None",
  "AccountShare.create",
  "shares",
  "roles",
  "Opportunity=Edit",
  "Account=Edit",
])
  test(`opportunity sharing establishes both private defaults and restores every resource: ${failure}`, async () => {
    const { withOpportunitySharing } =
      await import("../src/candidate-opportunity-sharing.ts");
    const events: string[] = [];
    const action = async (name: string) => {
      events.push(name);
      if (name === failure) throw new Error(name);
    };
    const run = withOpportunitySharing(
      (object: string, access: string) => action(`${object}=${access}`),
      () => action("AccountShare.create"),
      () => action("shares"),
      () => action("roles"),
    );
    if (failure === "none") await run;
    else await assert.rejects(run);
    assert.deepEqual(events.slice(-4), [
      "shares",
      "roles",
      "Opportunity=Edit",
      "Account=Edit",
    ]);
    if (events.includes("AccountShare.create")) {
      assert.deepEqual(events.slice(0, 3), [
        "Account=None",
        "Opportunity=None",
        "AccountShare.create",
      ]);
    } else assert.ok(["Account=None", "Opportunity=None"].includes(failure));
  });
