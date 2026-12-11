import test from "node:test";
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { readFileSync } from "node:fs";
import { mkdtemp, readFile, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { parse } from "yaml";
import { candidateAcceptanceMain } from "../src/candidate-acceptance-command.ts";
import { validateAcceptanceReport } from "../src/candidate-acceptance-contract.ts";
import { groupIDs } from "../src/candidate-acceptance-groups.ts";

interface Step {
  id?: string;
  uses?: string;
  run?: string;
  if?: string;
  env?: Record<string, string>;
  with?: Record<string, unknown>;
}
interface Job {
  needs?: string;
  if?: string;
  outputs?: Record<string, string>;
  strategy?: { "fail-fast": boolean; matrix: Record<string, string> };
  "timeout-minutes"?: number;
  services?: { postgres: { image: string } };
  steps: Step[];
}
interface Workflow {
  on: {
    push: { branches: string[] };
    pull_request: null;
    workflow_dispatch: { inputs: Record<string, unknown> };
  };
  permissions: Record<string, string>;
  concurrency: Record<string, unknown>;
  jobs: Record<string, Job>;
}
const load = (name: string): Workflow =>
  parse(
    readFileSync(
      new URL(`../../../../.github/workflows/${name}.yml`, import.meta.url),
      "utf8",
    ),
  );
const platform = load("platform");

test("platform workflow runs only on plan branches, pull requests and dispatch", () => {
  assert.deepEqual(Object.keys(platform.on).sort(), [
    "pull_request",
    "push",
    "workflow_dispatch",
  ]);
  assert.deepEqual(platform.on.push, { branches: ["plan-*"] });
  assert.deepEqual(platform.on.workflow_dispatch.inputs.group, {
    description: "Optional acceptance group (empty runs all groups)",
    type: "string",
    required: false,
    default: "",
  });
  assert.deepEqual(platform.permissions, { contents: "read" });
  assert.deepEqual(platform.concurrency, {
    group: "platform-${{ github.ref }}-${{ inputs.group }}",
    "cancel-in-progress": true,
  });
});

test("platform matrix comes from the groups job", () => {
  const groups = platform.jobs.groups;
  assert.ok(groups);
  assert.equal(groups["timeout-minutes"], 10);
  const discovery = groups.steps.find((step) => step.id === "groups")!;
  assert.match(
    discovery.run!,
    /scripts\/check-candidate-acceptance\.sh --json/,
  );
  assert.match(discovery.run!, /GITHUB_OUTPUT/);
  assert.deepEqual(groups.outputs, {
    jobs: "${{ steps.groups.outputs.jobs }}",
  });
  const acceptance = platform.jobs.acceptance;
  assert.equal(acceptance.needs, "groups");
  assert.deepEqual(acceptance.strategy, {
    "fail-fast": false,
    matrix: { group: "${{ fromJSON(needs.groups.outputs.jobs) }}" },
  });
  assert.equal(
    acceptance["timeout-minutes"],
    "${{ (matrix.group == 'database' || matrix.group == 'platform') && 130 || 45 }}",
  );
  assert.equal(acceptance.services?.postgres.image, "postgres:17");
  const run = acceptance.steps.find((step) => step.run?.includes("--group"))!;
  assert.equal(run.env?.GROUP, "${{ matrix.group }}");
  assert.equal(
    run.run,
    'scripts/check-candidate-acceptance.sh --group "$GROUP" --out "$RUNNER_TEMP/acceptance-$GROUP.json"',
  );
  const upload = acceptance.steps.find(
    (step) => step.uses === "actions/upload-artifact@v4",
  )!;
  assert.equal(upload.if, "always()");
  assert.equal(upload.with?.name, "acceptance-${{ matrix.group }}");
  assert.equal(
    upload.with?.path,
    "${{ runner.temp }}/acceptance-${{ matrix.group }}.json",
  );
});

test("workflow run strings reject all GitHub expression interpolation", () => {
  for (const name of ["platform", "compat"]) {
    for (const [id, job] of Object.entries(load(name).jobs)) {
      for (const step of job.steps) {
        assert.doesNotMatch(step.run ?? "", /\$\{\{/, `${name}.${id}`);
      }
    }
  }
});

test("dispatch group input reaches the shell only through env", () => {
  const select = platform.jobs.groups.steps.find(
    (step) => step.id === "groups",
  )!;
  assert.equal(select.env?.GROUP, "${{ inputs.group }}");
  assert.match(select.run!, /groups\.includes\(selected\)/);
  assert.match(select.run!, /selected \? \[selected\] : groups/);
});

test("group selection accepts registered groups and rejects shell payloads", async (t) => {
  const dir = await mkdtemp(join(tmpdir(), "acceptance-selection-"));
  t.after(() => rm(dir, { recursive: true, force: true }));
  const select = platform.jobs.groups.steps.find(
    (step) => step.id === "groups",
  )!;
  // Substitute discovery output only; never execute the acceptance script locally.
  const script = select.run!.replace(
    "scripts/check-candidate-acceptance.sh --json",
    "printf '%s' \"$TEST_GROUPS_JSON\"",
  );
  for (const [index, group] of [
    "",
    ...groupIDs,
    "unknown",
    "api; echo injected",
    "$(echo injected)",
    "api\njobs=[]",
  ].entries()) {
    const output = join(dir, `output-${index}`);
    const result = spawnSync("bash", ["-eo", "pipefail", "-c", script], {
      env: {
        ...process.env,
        GROUP: group,
        GITHUB_OUTPUT: output,
        TEST_GROUPS_JSON: JSON.stringify(groupIDs),
      },
      encoding: "utf8",
    });
    const content = await readFile(output, "utf8");
    if (!group || groupIDs.includes(group as (typeof groupIDs)[number])) {
      assert.equal(result.status, 0, result.stderr);
      assert.equal(
        content,
        `jobs=${JSON.stringify(group ? [group] : groupIDs)}\n`,
      );
    } else {
      assert.notEqual(result.status, 0);
      assert.equal(content, "");
    }
  }
});

test("combine job runs even when a group fails", () => {
  const combine = platform.jobs.combine;
  assert.ok(combine);
  assert.equal(combine["timeout-minutes"], 10);
  assert.equal(combine.needs, "acceptance");
  assert.equal(combine.if, "${{ !cancelled() && inputs.group == '' }}");
  const download = combine.steps.find(
    (step) => step.uses === "actions/download-artifact@v4",
  )!;
  assert.equal(download.with?.pattern, "acceptance-*");
  assert.equal(download.with?.["merge-multiple"], true);
  assert.equal(download.with?.path, "${{ runner.temp }}/acceptance-reports");
  // Cross-run identity is forbidden: leave the action scoped to this workflow run.
  assert.deepEqual(Object.keys(download.with!).sort(), [
    "merge-multiple",
    "path",
    "pattern",
  ]);
  const run = combine.steps.find((step) => step.run?.includes("--combine"))!;
  assert.equal(run.if, "always()");
  assert.match(run.run!, /mkdir -p "\$RUNNER_TEMP\/acceptance-reports"/);
  assert.match(run.run!, /find "\$RUNNER_TEMP\/acceptance-reports".*-print0/);
  assert.match(run.run!, /mapfile -d '' -t reports/);
  assert.match(
    run.run!,
    /--combine --out "\$RUNNER_TEMP\/candidate-acceptance.json" "\$\{reports\[@\]\}"/,
  );
  assert.doesNotMatch(run.run!, /\|\| true|continue-on-error|set \+e/);
  const upload = combine.steps.find(
    (step) => step.uses === "actions/upload-artifact@v4",
  )!;
  assert.equal(upload.if, "always()");
  assert.equal(upload.with?.name, "candidate-acceptance-summary");
  assert.equal(
    upload.with?.path,
    "${{ runner.temp }}/candidate-acceptance.json",
  );
});

test("compat workflow no longer runs on every push", () => {
  const compat = load("compat");
  assert.deepEqual(compat.on.push, { branches: ["plan-*"] });
  assert.ok("pull_request" in compat.on);
  assert.deepEqual(Object.keys(compat.on.workflow_dispatch.inputs), [
    "target",
    "api_version",
    "disposable",
  ]);
});

test("every acceptance group retains the platform tool and dependency setup", () => {
  const steps = platform.jobs.acceptance.steps;
  for (const action of [
    "actions/checkout@v4",
    "actions/setup-go@v5",
    "actions/setup-node@v4",
    "actions/setup-python@v5",
  ]) {
    assert.ok(
      steps.some((step) => step.uses === action),
      action,
    );
  }
  const node = steps.find((step) => step.uses === "actions/setup-node@v4")!;
  assert.equal(node.with?.["node-version"], "24.22.3");
  assert.equal(node.with?.cache, "npm");
  assert.match(
    String(node.with?.["cache-dependency-path"]),
    /web\/package-lock.json/,
  );
  assert.match(
    String(node.with?.["cache-dependency-path"]),
    /compat\/clients\/node\/package-lock.json/,
  );
  assert.equal(
    steps.find((step) => step.uses === "actions/setup-go@v5")!.with?.[
      "go-version-file"
    ],
    "go.mod",
  );
  assert.equal(
    steps.find((step) => step.uses === "actions/setup-python@v5")!.with?.[
      "python-version"
    ],
    "3.12.16",
  );
  const runs = steps.map((step) => step.run ?? "").join("\n");
  for (const command of [
    "go mod download",
    "npm ci --prefix compat/clients/node --ignore-scripts",
    "npm ci --prefix web --ignore-scripts",
    "playwright install --with-deps chromium",
    "python -m venv compat/clients/python/.venv",
    ".venv/bin/pip install -r compat/clients/python/requirements.lock",
  ]) {
    assert.ok(runs.includes(command), command);
  }
});

test("combine CLI with zero report paths publishes a blocked full summary", async (t) => {
  const dir = await mkdtemp(join(tmpdir(), "acceptance-workflow-"));
  t.after(() => rm(dir, { recursive: true, force: true }));
  const out = join(dir, "candidate-acceptance.json");
  assert.equal(await candidateAcceptanceMain(["combine", "--out", out], {}), 2);
  const report = JSON.parse(await readFile(out, "utf8"));
  validateAcceptanceReport(report);
  assert.equal(report.scope, "full");
  assert.equal(report.outcome, "blocked");
  assert.equal(report.acceptanceEligible, false);
  assert.deepEqual(report.groups, []);
});
