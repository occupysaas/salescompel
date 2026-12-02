import test from "node:test";
import assert from "node:assert/strict";

test("opportunity CLI logs in first under its own alias and pins both data commands", async () => {
  const { opportunityCli } =
    await import("../src/candidate-opportunity-cli.ts");
  const calls: string[][] = [];
  const sf = await opportunityCli(
    async (args) => {
      calls.push(args);
      return {
        exit: 0,
        json: {
          result: { id: "006", success: true, records: [], totalSize: 0 },
        },
      };
    },
    "run",
    "https://localhost:8443",
  );
  assert.deepEqual(calls, [
    [
      "org",
      "login",
      "access-token",
      "--instance-url",
      "https://localhost:8443",
      "--alias",
      "p38-admin-run",
      "--no-prompt",
    ],
  ]);
  await sf.create("p38 cli");
  await sf.query("006");
  assert.equal(calls.length, 3);
  for (const args of calls.slice(1)) {
    assert.equal(args[args.indexOf("--target-org") + 1], "p38-admin-run");
    assert.equal(args[args.indexOf("--api-version") + 1], "65.0");
    assert.ok(!args.includes("oauth-run"));
  }
  assert.deepEqual(calls[1].slice(0, 3), ["data", "create", "record"]);
  assert.equal(
    calls[1][calls[1].indexOf("--values") + 1],
    "Name='p38 cli' StageName=Prospecting CloseDate=2026-12-31",
  );
  assert.deepEqual(calls[2].slice(0, 2), ["data", "query"]);
});

test("opportunity CLI cannot issue a data command after a failed login", async () => {
  const { opportunityCli } =
    await import("../src/candidate-opportunity-cli.ts");
  const calls: string[][] = [];
  await assert.rejects(
    opportunityCli(
      async (args) => {
        calls.push(args);
        return { exit: 2, json: {} };
      },
      "run",
      "https://localhost:8443",
    ),
  );
  assert.equal(calls.length, 1);
  assert.deepEqual(calls[0].slice(0, 3), ["org", "login", "access-token"]);
});
