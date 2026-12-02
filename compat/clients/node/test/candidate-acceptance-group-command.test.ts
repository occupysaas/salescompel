import test from "node:test";
import assert from "node:assert/strict";
import { mkdtemp, mkdir, readFile, writeFile, rm } from "node:fs/promises";
import { spawnSync } from "node:child_process";
import { join } from "node:path";
import { tmpdir } from "node:os";
import { ROOT } from "../src/versions.ts";
import {
  acceptanceGroups,
  groupIDs,
} from "../src/candidate-acceptance-groups.ts";

test("shell entry point maps selectors and preserves literal arguments without running acceptance", async (t) => {
  const root = await mkdtemp(join(tmpdir(), "group-shell-"));
  t.after(() => rm(root, { recursive: true, force: true }));
  await mkdir(join(root, "scripts"));
  const bin = join(root, "compat/clients/node/node_modules/.bin");
  await mkdir(bin, { recursive: true });
  const script = join(root, "scripts/check-candidate-acceptance.sh");
  await writeFile(
    script,
    await readFile(join(ROOT, "scripts/check-candidate-acceptance.sh")),
  );
  // A stand-in executable records argv; no harness is executed.
  await writeFile(
    join(bin, "tsx"),
    `#!${process.execPath}\nprocess.stdout.write(JSON.stringify(process.argv.slice(2)));\n`,
    { mode: 0o700 },
  );
  for (const [input, expected] of [
    [
      ["--out", "/tmp/a b.json"],
      ["full", "--out", "/tmp/a b.json"],
    ],
    [
      ["--group", "api", "--out", "/tmp/a b.json"],
      ["group", "api", "--out", "/tmp/a b.json"],
    ],
    [["--list"], ["--list"]],
    [["--json"], ["--json"]],
    [
      ["--group", "$(exit 99)", "--out", "/tmp/x.json"],
      ["group", "$(exit 99)", "--out", "/tmp/x.json"],
    ],
  ]) {
    const r = spawnSync("bash", [script, ...input], { encoding: "utf8" });
    assert.equal(r.status, 0, r.stderr);
    assert.deepEqual(JSON.parse(r.stdout), [
      "compat/clients/node/src/candidate-acceptance-command.ts",
      ...expected,
    ]);
  }
  assert.equal(spawnSync("bash", [script, "--group"]).status, 1);
});

test("direct CLI discovery emits only machine-readable data without an acceptance banner", () => {
  for (const flag of ["--json", "--list"]) {
    const r = spawnSync(
      process.execPath,
      ["--import", "tsx", "src/candidate-acceptance-command.ts", flag],
      {
        cwd: join(ROOT, "compat/clients/node"),
        env: { PATH: process.env.PATH },
        encoding: "utf8",
      },
    );
    assert.equal(r.status, 0, r.stderr);
    if (flag === "--json") assert.deepEqual(JSON.parse(r.stdout), groupIDs);
    else
      assert.equal(
        r.stdout,
        groupIDs
          .map((g) => `${g}: ${acceptanceGroups[g].join(" ")}\n`)
          .join(""),
      );
  }
});

test("positional discovery-looking arguments do not suppress the failure banner", () => {
  for (const name of ["--json", "--list"]) {
    const r = spawnSync(
      process.execPath,
      ["--import", "tsx", "src/candidate-acceptance-command.ts", "--", name],
      {
        cwd: join(ROOT, "compat/clients/node"),
        env: { PATH: process.env.PATH },
        encoding: "utf8",
      },
    );
    assert.equal(r.status, 1);
    assert.match(r.stdout, /Candidate acceptance failed;/);
  }
});
