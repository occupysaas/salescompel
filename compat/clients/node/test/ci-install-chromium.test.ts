import test, { type TestContext } from "node:test";
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { ROOT } from "../src/versions.ts";

// Runs the script with stubs for npm and node that log their arguments. The
// browser launches once the log holds more than launchAfter installs.
async function install(
  t: TestContext,
  launchAfter: number,
  npmFails = false,
): Promise<{ status: number | null; installs: string[] }> {
  const dir = await mkdtemp(join(tmpdir(), "chromium-"));
  t.after(() => rm(dir, { recursive: true, force: true }));
  const log = join(dir, "log");
  await writeFile(log, "");
  await writeFile(
    join(dir, "npm"),
    `#!/bin/sh\necho "$*" >> "${log}"\nexit ${npmFails ? 1 : 0}\n`,
    { mode: 0o700 },
  );
  await writeFile(
    join(dir, "node"),
    `#!/bin/sh\n[ "$(wc -l < "${log}")" -gt ${launchAfter} ]\n`,
    { mode: 0o700 },
  );
  const r = spawnSync("bash", ["scripts/ci-install-chromium.sh"], {
    cwd: ROOT,
    env: {
      ...process.env,
      PATH: `${dir}:${process.env.PATH}`,
      RETRY_SECONDS: "0",
    },
    encoding: "utf8",
  });
  const installs = (await readFile(log, "utf8")).trim().split("\n");
  return { status: r.status, installs };
}
const plain = "--prefix web exec -- playwright install chromium";
const withDeps = "--prefix web exec -- playwright install --with-deps chromium";

test("a browser that launches needs no system packages", async (t) => {
  assert.deepEqual(await install(t, 0), { status: 0, installs: [plain] });
});

test("system packages are installed only when the launch fails", async (t) => {
  assert.deepEqual(await install(t, 1), {
    status: 0,
    installs: [plain, withDeps],
  });
});

test("a failed install is retried once and then fails the step", async (t) => {
  assert.deepEqual(await install(t, 99, true), {
    status: 1,
    installs: [plain, withDeps, withDeps],
  });
});

test("a browser that never launches fails the step", async (t) => {
  assert.equal((await install(t, 99)).status, 1);
});
