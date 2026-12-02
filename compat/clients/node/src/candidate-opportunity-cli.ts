import assert from "node:assert/strict";

type Run = (
  args: string[],
) => Promise<{ exit: number | null; json: Record<string, any> }>;

// The login is awaited before any data operation can be obtained. The caller
// supplies sfAs with its private SF_ACCESS_TOKEN environment; tokens aren't args.
export async function opportunityCli(run: Run, runId: string, url: string) {
  const alias = "p38-admin-" + runId;
  const execute = async (args: string[]) => {
    const response = await run(args);
    assert.equal(response.exit, 0, "Opportunity CLI command succeeds");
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
    create: async (name: string) =>
      (await execute([
        "data",
        "create",
        "record",
        ...target,
        "-s",
        "Opportunity",
        "--values",
        `Name='${name}' StageName=Prospecting CloseDate=2026-12-31`,
      ])) as { id: string; success: boolean },
    query: async (id: string) =>
      (await execute([
        "data",
        "query",
        ...target,
        "--query",
        `SELECT Id, Name, StageName FROM Opportunity WHERE Id = '${id}'`,
      ])) as { records: Record<string, any>[]; totalSize: number },
  };
}
