import test from "node:test";
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { readFileSync } from "node:fs";
import { mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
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
  "continue-on-error"?: boolean;
}
interface Job {
  needs?: string | string[];
  if?: string;
  outputs?: Record<string, string>;
  strategy?: { "fail-fast": boolean; matrix: Record<string, string> };
  "timeout-minutes"?: number | string;
  env?: Record<string, string>;
  services?: { postgres: { image: string } };
  steps: Step[];
  // A job that calls a reusable workflow has uses and with instead of steps.
  uses?: string;
  with?: Record<string, unknown>;
}
interface Workflow {
  on: {
    push?: { branches: string[] };
    pull_request?: unknown;
    schedule?: unknown;
    workflow_call?: unknown;
    workflow_dispatch: { inputs: Record<string, unknown> } | null;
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
const full = load("full");
const usesAction = (step: Step, action: string) =>
  step.uses?.startsWith(`${action}@`) ?? false;

test("platform workflow runs only on pull requests and dispatch", () => {
  assert.deepEqual(Object.keys(platform.on).sort(), [
    "pull_request",
    "workflow_dispatch",
  ]);
  assert.ok(!("push" in platform.on));
  assert.deepEqual(platform.on.workflow_dispatch?.inputs.group, {
    description: "Run only this acceptance group (empty runs all)",
    required: false,
    default: "",
  });
  assert.deepEqual(platform.permissions, { contents: "read" });
  assert.equal(platform.concurrency["cancel-in-progress"], true);
});

test("platform matrix comes from the select job", () => {
  const select = platform.jobs.select;
  assert.ok(select);
  const step = select.steps.find((s) => s.id === "select")!;
  assert.match(step.run!, /go run \.\/cmd\/ci-select/);
  assert.match(step.run!, /GITHUB_OUTPUT/);
  assert.deepEqual(select.outputs, {
    selection: "${{ steps.select.outputs.selection }}",
  });
  const acceptance = platform.jobs.acceptance;
  assert.equal(acceptance.needs, "select");
  assert.deepEqual(acceptance.strategy, {
    "fail-fast": false,
    matrix: {
      group: "${{ fromJSON(needs.select.outputs.selection).Groups }}",
    },
  });
  assert.equal(
    acceptance["timeout-minutes"],
    "${{ startsWith(matrix.group, 'go-') && 130 || 45 }}",
  );
  assert.equal(
    acceptance.env?.SC_GO_SHARDS,
    "${{ fromJSON(needs.select.outputs.selection).GoShards || '' }}",
  );
  assert.equal(acceptance.services?.postgres.image, "postgres:17");
  const run = acceptance.steps.find((step) => step.run?.includes("--group"))!;
  assert.equal(run.env?.GROUP, "${{ matrix.group }}");
  assert.equal(
    run.run,
    'scripts/check-candidate-acceptance.sh --group "$GROUP" --out "$RUNNER_TEMP/acceptance-$GROUP.json"',
  );
  const upload = acceptance.steps.find((step) =>
    usesAction(step, "actions/upload-artifact"),
  )!;
  assert.equal(upload.if, "always()");
  assert.equal(upload.with?.name, "acceptance-${{ matrix.group }}");
  assert.equal(
    upload.with?.path,
    "${{ runner.temp }}/acceptance-${{ matrix.group }}.json\n${{ runner.temp }}/go-times-acceptance-${{ matrix.group }}.json\n",
  );
  const gate = platform.jobs.gate;
  assert.equal(gate.if, "always()");
  assert.deepEqual(gate.needs, ["select", "core", "acceptance"]);
});

test("both suites install Chromium through the script, and only pull requests cache it", () => {
  for (const [name, workflow] of [
    ["platform", platform],
    ["full", full],
  ] as const) {
    const steps = workflow.jobs.acceptance.steps;
    const at = steps.findIndex(
      (s) => s.run === "scripts/ci-install-chromium.sh",
    );
    assert.ok(at > 0, name);
    const cache = steps.filter((s) => usesAction(s, "actions/cache"));
    if (name === "full") {
      assert.deepEqual(cache, []);
      continue;
    }
    assert.equal(cache.length, 1);
    assert.match(cache[0].uses!, /^actions\/cache@[a-f0-9]{40}$/);
    assert.equal(cache[0].with?.path, "~/.cache/ms-playwright");
    assert.match(
      String(cache[0].with?.key),
      /hashFiles\('web\/package-lock\.json'\)/,
    );
    assert.ok(steps.indexOf(cache[0]) < at);
  }
});

test("the full suite's summary step cannot fail the run", () => {
  const step = full.jobs.combine.steps.find((s) =>
    s.run?.includes("candidate-acceptance-summary.ts"),
  )!;
  assert.equal(step["continue-on-error"], true);
  assert.equal(step.if, "always()");
});

test("workflow run strings reject all GitHub expression interpolation", () => {
  for (const name of ["platform", "compat", "full", "release"]) {
    for (const [id, job] of Object.entries(load(name).jobs)) {
      for (const step of job.steps ?? []) {
        assert.doesNotMatch(step.run ?? "", /\$\{\{/, `${name}.${id}`);
      }
    }
  }
});

test("dispatch group input reaches the shell only through env", () => {
  const select = platform.jobs.select.steps.find(
    (step) => step.id === "select",
  )!;
  assert.equal(select.env?.GROUP, "${{ github.event.inputs.group }}");
  assert.doesNotMatch(select.run!, /inputs\.group/);
  assert.match(select.run!, /jq -c --arg g "\$GROUP"/);
});

test("group selection accepts registered groups and rejects shell payloads", async (t) => {
  const dir = await mkdtemp(join(tmpdir(), "acceptance-selection-"));
  t.after(() => rm(dir, { recursive: true, force: true }));
  const select = platform.jobs.select.steps.find(
    (step) => step.id === "select",
  )!;
  // Substitute the selector output only; never run the acceptance script locally.
  const script = select.run!.replace(
    /go run \.\/cmd\/ci-select [^)]*/,
    "printf '%s' \"$TEST_SELECTION_JSON\"",
  );
  assert.notEqual(script, select.run);
  const selection = { Full: true, Groups: groupIDs, SkipGo: "" };
  for (const [index, group] of [
    "",
    ...groupIDs,
    "unknown",
    "api; echo injected",
    "$(echo injected)",
    "api\njobs=[]",
  ].entries()) {
    const output = join(dir, `output-${index}`);
    await writeFile(output, "");
    const result = spawnSync("bash", ["-eo", "pipefail", "-c", script], {
      env: {
        ...process.env,
        BASE: "main",
        FULL: "true",
        GROUP: group,
        GITHUB_OUTPUT: output,
        TEST_SELECTION_JSON: JSON.stringify(selection),
      },
      encoding: "utf8",
    });
    const content = await readFile(output, "utf8");
    assert.doesNotMatch(result.stdout + result.stderr, /^injected$/m);
    if (!group || groupIDs.includes(group as (typeof groupIDs)[number])) {
      assert.equal(result.status, 0, result.stderr);
      const written = content.match(/^selection=(.*)\n$/);
      assert.ok(written, content);
      assert.deepEqual(
        JSON.parse(written[1]!).Groups,
        group ? [group] : groupIDs,
      );
    } else {
      assert.notEqual(result.status, 0);
      assert.equal(content, "");
    }
  }
});

test("full suite combine job runs even when a group fails", () => {
  const combine = full.jobs.combine;
  assert.ok(combine);
  assert.equal(combine["timeout-minutes"], 10);
  assert.deepEqual(combine.needs, ["check", "acceptance"]);
  assert.equal(
    combine.if,
    "${{ !cancelled() && needs.check.outputs.run == 'true' }}",
  );
  assert.doesNotMatch(combine.if!, /success\(\)/);
  const download = combine.steps.find((step) =>
    usesAction(step, "actions/download-artifact"),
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
  const upload = combine.steps.find((step) =>
    usesAction(step, "actions/upload-artifact"),
  )!;
  assert.equal(upload.if, "always()");
  assert.equal(upload.with?.name, "candidate-acceptance-summary");
  assert.equal(
    upload.with?.path,
    "${{ runner.temp }}/candidate-acceptance.json",
  );
});

test("full suite checks out the requested commit and restores no caches", () => {
  // A job that calls a reusable workflow passes the requested commit on, and
  // the called workflow's steps meet the same rules.
  const jobs: [string, Job][] = [];
  for (const [id, job] of Object.entries(full.jobs)) {
    if (job.uses) {
      const called = /^\.\/\.github\/workflows\/([\w-]+)\.yml$/.exec(job.uses);
      assert.ok(called, `${id} calls ${job.uses}`);
      assert.equal(job.with?.sha, "${{ inputs.sha || github.sha }}", id);
      for (const [inner, innerJob] of Object.entries(load(called[1]).jobs)) {
        jobs.push([`${id}/${inner}`, innerJob]);
      }
    } else {
      jobs.push([id, job]);
    }
  }
  for (const [id, job] of jobs) {
    for (const step of job.steps) {
      if (usesAction(step, "actions/checkout")) {
        assert.equal(step.with?.ref, "${{ inputs.sha || github.sha }}", id);
      }
      if (
        usesAction(step, "actions/setup-node") ||
        usesAction(step, "actions/setup-python")
      ) {
        assert.ok(!("cache" in (step.with ?? {})), `${id} ${step.uses}`);
      }
      if (usesAction(step, "actions/setup-go")) {
        assert.equal(step.with?.cache, false, id);
      }
    }
  }
});

test("compat workflow no longer runs on every push", () => {
  const compat = load("compat");
  assert.ok(!("push" in compat.on));
  assert.ok("pull_request" in compat.on);
  assert.deepEqual(Object.keys(compat.on.workflow_dispatch!.inputs), [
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
    "scripts/ci-install-chromium.sh",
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
