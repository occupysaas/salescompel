import assert from "node:assert/strict";

type Run = (
  args: string[],
) => Promise<{ exit: number | null; json: Record<string, any> }>;

// The login is awaited before any data operation can be obtained. The caller
// supplies sfAs with its private SF_ACCESS_TOKEN environment; tokens aren't args.
export async function recordCli(run: Run, alias: string, url: string) {
  const execute = async (args: string[]) => {
    const response = await run(args);
    assert.equal(response.exit, 0, "CLI command succeeds");
    return response.json.result;
  };
  await execute([
    "org",
    "login",
    "access-token",
    "--instance-url",
    url,
    "--alias",
    alias,
    "--no-prompt",
  ]);
  const target = ["--target-org", alias, "--api-version", "65.0"];
  return {
    create: async (object: string, values: string) =>
      (await execute([
        "data",
        "create",
        "record",
        ...target,
        "-s",
        object,
        "--values",
        values,
      ])) as { id: string; success: boolean },
    query: async (soql: string, extra: string[] = []) =>
      (await execute([
        "data",
        "query",
        ...target,
        "--query",
        soql,
        ...extra,
      ])) as {
        records: Record<string, any>[];
        totalSize: number;
      },
  };
}

export async function opportunityCli(run: Run, runId: string, url: string) {
  const cli = await recordCli(run, "p38-admin-" + runId, url);
  return {
    create: (name: string) =>
      cli.create(
        "Opportunity",
        `Name='${name}' StageName=Qualify CloseDate=2026-12-31`,
      ),
    query: (id: string) =>
      cli.query(
        `SELECT Id, Name, StageName FROM Opportunity WHERE Id = '${id}'`,
      ),
  };
}
