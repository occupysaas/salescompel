import {
  readSelection,
  playwrightArgs,
} from "./candidate-acceptance-selection.ts";
import { candidateNodeTestArgs } from "./candidate-acceptance-names.ts";
import { playwrightFailures } from "./candidate-acceptance-browser-failures.ts";
import { goFailures, goSlowest } from "./candidate-acceptance-go-failures.ts";
import { platformGates } from "./candidate-acceptance-platform.ts";
import { includesGate, needsServer } from "./candidate-acceptance-groups.ts";
import {
  provisionGroupFixtures,
  prepareGroupBindings,
  auditGroupEvidence,
} from "./candidate-acceptance-group-setup.ts";
import {
  bootstrapSchemaDatabase,
  runSchemaGate,
  verifySchemaRestart,
  cleanupSchema,
} from "./candidate-schema.ts";
import { runOAuthGate, verifyOAuthRestart } from "./candidate-oauth.ts";
import { readFile, writeFile, readdir, mkdir } from "node:fs/promises";
import { join } from "node:path";
import { randomBytes } from "node:crypto";
import { ROOT } from "./versions.ts";
import {
  newReport,
  aggregateReport,
  assessCoverage,
  categories,
  type GateID,
  type ParsedResult,
  type AcceptanceReport,
} from "./candidate-acceptance-contract.ts";
import {
  preflightAcceptance,
  collectSourceBindings,
  assetDigest,
  type AcceptanceOptions,
  type GateContext,
} from "./candidate-acceptance-preflight.ts";
import {
  runCommand,
  stopOwnedProcesses,
  type CommandResult,
  type ProcessContext,
} from "./candidate-acceptance-process.ts";
import {
  readGateResult,
  mergeGateResults,
  digest,
} from "./candidate-acceptance-results.ts";
import {
  cleanupSteps,
  prepareCandidate,
  startCandidate,
  restartCandidate,
  stopCandidate,
  stopAcceptanceSmtpSink,
  type OwnedService,
} from "./candidate-acceptance-service.ts";
import { cleanupFixtures } from "./candidate-acceptance-fixtures.ts";
import {
  stepResult,
  runNativeCLI,
  seedRestartFixture,
  verifyRestartFixture,
} from "./candidate-acceptance-clients.ts";
import {
  runGoTests,
  databaseCommandTimeout,
} from "./candidate-acceptance-database.ts";
// Mocked frame specs need the served assets and reporter, never live credentials.
export function mockedBrowserEnvironment(
  env: NodeJS.ProcessEnv,
): NodeJS.ProcessEnv {
  const allowed = [
    "PATH",
    "HOME",
    "LANG",
    "LC_ALL",
    "TMPDIR",
    "SYSTEMROOT",
    "NODE_EXTRA_CA_CERTS",
    "CHROMIUM_PATH",
    "CANDIDATE_URL",
    "CANDIDATE_ACCEPTANCE",
  ];
  return Object.fromEntries(
    Object.entries(env).filter(([key]) => allowed.includes(key)),
  );
}
// Step results use a separate namespace from persistence fixtures (restart.json).
export async function publishStepResult(
  c: GateContext,
  id: "cli" | "oauth" | "schema" | "restart",
  parsed: ParsedResult,
) {
  const path = join(c.scratch, id + "-result.json");
  const bytes = JSON.stringify(parsed) + "\n";
  await writeFile(path, bytes, { flag: "wx", mode: 0o600 });
  await writeFile(
    path + ".binding.json",
    JSON.stringify({
      schemaVersion: 1,
      runId: c.runId,
      gate: id,
      source: c.bindings.source,
      digest: digest(bytes),
      exitCode: parsed.exitCode,
      complete: parsed.complete,
    }),
    { flag: "wx", mode: 0o600 },
  );
  return {
    parsed: await readGateResult("steps", path, c.runId),
    sha256: digest(bytes),
  };
}
interface AcceptanceSignals {
  attach(c: ProcessContext): void;
}
export async function withAcceptanceSignals<T>(
  action: (signals: AcceptanceSignals) => Promise<T>,
): Promise<T> {
  let interrupted = false;
  let context: ProcessContext | undefined;
  const handler = () => {
    interrupted = true;
    if (context) {
      context.interrupted = true;
      void stopOwnedProcesses(context).catch(() => {});
    }
  };
  process.on("SIGINT", handler);
  process.on("SIGTERM", handler);
  try {
    return await action({
      attach(c) {
        context = c;
        if (interrupted) handler();
      },
    });
  } finally {
    process.off("SIGINT", handler);
    process.off("SIGTERM", handler);
  }
}
export { candidateNodeTestArgs };

export async function runAcceptance(
  options: AcceptanceOptions,
  env: NodeJS.ProcessEnv,
  signals?: AcceptanceSignals,
): Promise<AcceptanceReport> {
  if (!signals)
    return withAcceptanceSignals((owned) => runAcceptance(options, env, owned));
  const selection = readSelection(env);
  const coverageSelection = options.scope === "group" ? selection : undefined;
  let report = newReport(
      randomBytes(12).toString("hex"),
      options.scope,
      options.group,
      coverageSelection,
    ),
    c: GateContext | undefined,
    service: OwnedService | undefined,
    active: GateID = "bindings";
  const setFailure = (id: GateID, category: string, blocked = false) => {
    const g = report.gates.find((g) => g.id === id)!;
    g.outcome = blocked ? "blocked" : "failed";
    g.categories = [
      (categories as readonly string[]).includes(category)
        ? category
        : "PROCESS",
    ];
    g.finishedAt = new Date().toISOString();
    g.startedAt ??= g.finishedAt;
  };
  const step = async (id: GateID, fn: () => Promise<ParsedResult>) => {
    if (!includesGate(options.scope, options.group, id)) return;
    active = id;
    const startedAt = new Date().toISOString();
    report.gates.find((g) => g.id === id)!.startedAt = startedAt;
    let parsed = await fn();
    if (id === "cli" || id === "oauth" || id === "schema" || id === "restart") {
      const saved = await publishStepResult(c!, id, parsed);
      parsed = saved.parsed;
      report.evidence.push({ gate: id, sha256: saved.sha256 });
    }
    const gate = {
      ...assessCoverage(id, parsed, coverageSelection),
      startedAt,
      finishedAt: new Date().toISOString(),
    };
    report.gates[report.gates.findIndex((g) => g.id === id)] = gate;
    if (gate.outcome !== "passed") throw new Error("COVERAGE");
  };
  try {
    c = await preflightAcceptance(options, env, (context) => {
      c = context;
      console.error(`Private candidate diagnostics: ${context.scratch}`);
      signals.attach(context.processes);
    });
    const ctx = c;
    report = newReport(
      c.runId,
      options.scope,
      options.group,
      coverageSelection,
    );
    report.bindings = c.bindings;
    const command = async (
      executable: string,
      argv: string[],
      gate: GateID,
      extra: NodeJS.ProcessEnv = {},
      cwd = ROOT,
    ) =>
      runCommand(
        {
          executable,
          argv,
          cwd,
          env: { ...ctx.env, ...extra },
          timeout: databaseCommandTimeout(gate),
        },
        ctx.processes,
        gate,
      );
    const bind = async (path: string, r: CommandResult, gate: GateID) => {
      const bytes = await readFile(path);
      await writeFile(
        path + ".binding.json",
        JSON.stringify({
          schemaVersion: 1,
          runId: ctx.runId,
          gate,
          source: ctx.bindings.source,
          digest: digest(bytes),
          exitCode: r.exitCode,
          complete: r.complete,
        }),
        { flag: "wx", mode: 0o600 },
      );
    };
    const load = async (
      kind: "go" | "node" | "playwright" | "steps",
      path: string,
      gate: GateID,
    ) => {
      const b = JSON.parse(await readFile(path + ".binding.json", "utf8"));
      if (b.gate !== gate || b.source !== ctx.bindings.source)
        throw new Error("RESULT");
      if (kind === "playwright")
        for (const line of playwrightFailures(await readFile(path, "utf8")))
          console.error(line);
      if (kind === "go") {
        const text = await readFile(path, "utf8");
        for (const line of [...goFailures(text), ...goSlowest(text)])
          console.error(line);
      }
      const result = await readGateResult(
        kind,
        path,
        ctx.runId,
        Boolean(selection.goPackages || selection.goSkip),
      );
      report.evidence.push({ gate, sha256: digest(await readFile(path)) });
      return result;
    };
    const done = (r: CommandResult) => {
      if (r.exitCode !== 0 || !r.complete)
        throw new Error(
          ctx.processes.interrupted
            ? "SIGNAL"
            : Date.now() >= ctx.deadline
              ? "TIMEOUT"
              : "PROCESS",
        );
    };
    const bindCandidate = async () => {
      active = "bindings";
      await prepareCandidate(ctx);
      ctx.bindings.binary = digest(await readFile(ctx.binary));
      ctx.bindings.assets = await assetDigest();
      await step("bindings", async () =>
        stepResult(ctx, "bindings", [
          "bindings/source",
          "bindings/tools",
          "bindings/artifacts",
        ]),
      );
    };
    await bootstrapSchemaDatabase(ctx);
    if (options.scope === "group")
      await prepareGroupBindings(options, ctx, bindCandidate);
    if (options.scope !== "candidate-only") {
      const goSelection = { ...selection, runId: ctx.runId };
      await step("database", async () => {
        const parsed = await runGoTests("database", command, load, goSelection);
        const vet = await command("go", ["vet", "./..."], "database");
        done(vet);
        return mergeGateResults("database", [
          parsed,
          stepResult(ctx, "database", ["database/vet"]),
        ]);
      });
      for (const gate of platformGates)
        await step(gate, () => runGoTests(gate, command, load, goSelection));
      await step("lab", async () => {
        const path = join(ctx.scratch, "lab.jsonl"),
          r = await command(
            "npm",
            ["--prefix", "compat/clients/node", "run", "check"],
            "lab",
            { CANDIDATE_NODE_REPORT: path },
          );
        await bind(path, r, "lab");
        return load("node", path, "lab");
      });
      await step("web", async () => {
        const path = join(ctx.scratch, "web-unit.jsonl"),
          files = (await readdir(join(ROOT, "web/test")))
            .filter((f) => f.endsWith(".test.ts"))
            .map((f) => "test/" + f),
          unit = await command(
            process.execPath,
            [
              "--experimental-strip-types",
              "--test",
              "--test-reporter=" +
                join(
                  ROOT,
                  "compat/clients/node/src/candidate-acceptance-node-reporter.mjs",
                ),
              "--test-reporter-destination=" + path,
              ...files,
            ],
            "web",
            {},
            join(ROOT, "web"),
          );
        await bind(path, unit, "web");
        const build = await command(
          "npm",
          ["--prefix", "web", "run", "build"],
          "web",
        );
        done(build);
        return mergeGateResults("web", [
          await load("node", path, "web"),
          stepResult(ctx, "web", ["web/build"]),
        ]);
      });
    }
    if (options.scope !== "group") await bindCandidate();
    if (options.scope !== "group" || needsServer(options.group))
      service = await startCandidate(ctx);
    await provisionGroupFixtures(options, ctx, (id) => {
      active = id;
    });
    await step("jsforce", async () => {
      const path = join(ctx.scratch, "jsforce.jsonl"),
        r = await command(
          process.execPath,
          candidateNodeTestArgs(
            join(
              ROOT,
              "compat/clients/node/src/candidate-acceptance-node-reporter.mjs",
            ),
            path,
          ),
          "jsforce",
          { RUN_CANDIDATE: "1" },
          join(ROOT, "compat/clients/node"),
        );
      await bind(path, r, "jsforce");
      return load("node", path, "jsforce");
    });
    await step("python", async () => {
      const path = join(ctx.scratch, "python.json"),
        r = await command(
          ctx.python,
          ["scripts/candidate-python.py"],
          "python",
          { CANDIDATE_STEP_REPORT: path },
        );
      await bind(path, r, "python");
      return load("steps", path, "python");
    });
    await step("cli", () => runNativeCLI(ctx));
    await step("oauth", () => runOAuthGate(ctx));
    await step("schema", () => runSchemaGate(ctx));
    await step("restart", async () => {
      await seedRestartFixture(ctx);
      service = await restartCandidate(ctx, service!);
      return mergeGateResults("restart", [
        await verifyRestartFixture(ctx),
        await verifyOAuthRestart(ctx),
        await verifySchemaRestart(ctx),
      ]);
    });
    await step("connected-browser", async () => {
      const path = join(ctx.scratch, "connected.json"),
        r = await command(
          "npm",
          playwrightArgs([], selection.playwrightSkip),
          "connected-browser",
          {
            CANDIDATE_BROWSER_REPORT: path,
            CANDIDATE_BROWSER_OUTPUT: join(ctx.scratch, "connected-browser"),
          },
        );
      await bind(path, r, "connected-browser");
      return load("playwright", path, "connected-browser");
    });
    if (options.scope !== "candidate-only")
      await step("preview", async () => {
        const path = join(ctx.scratch, "preview.json");
        const previewEnv: NodeJS.ProcessEnv = {
          ...mockedBrowserEnvironment(ctx.env),
          CANDIDATE_BROWSER_REPORT: path,
          CANDIDATE_BROWSER_OUTPUT: join(ctx.scratch, "preview-browser"),
        };
        const r = await runCommand(
          {
            executable: "npm",
            argv: playwrightArgs(
              ["record-page.spec.ts", "form.spec.ts", "a11y.spec.ts"],
              selection.playwrightSkip,
            ),
            cwd: ROOT,
            env: previewEnv,
          },
          ctx.processes,
          "preview",
        );
        await bind(path, r, "preview");
        return load("playwright", path, "preview");
      });
    await auditGroupEvidence(options, ctx, report);
    const final = await collectSourceBindings();
    if (
      final.source !== ctx.bindings.source ||
      final.revision !== ctx.bindings.revision ||
      (options.scope !== "candidate-only" && !final.clean) ||
      (await assetDigest()) !== ctx.bindings.assets ||
      digest(await readFile(ctx.binary)) !== ctx.bindings.binary
    )
      throw new Error("SOURCE");
  } catch (e: unknown) {
    const err = e as {
      context?: GateContext;
      message?: string;
      gate?: string;
    };
    c ??= err.context;
    const code = c?.processes.interrupted
      ? "SIGNAL"
      : typeof err.message === "string" &&
          (categories as readonly string[]).includes(err.message)
        ? err.message
        : "PROCESS";
    setFailure(
      err.gate === "oauth" ? "oauth" : active,
      code,
      ["PREREQUISITE", "SOURCE", "TIMEOUT", "SIGNAL"].includes(code),
    );
  } finally {
    if (c) {
      try {
        report.cleanup = await cleanupFixtures(c);
        await cleanupSchema(c);
      } catch {
        report.cleanup.verified = false;
      }
      try {
        if (service) await stopCandidate(service);
        await stopAcceptanceSmtpSink(c);
        await stopOwnedProcesses(c.processes);
        await cleanupSchema(c, true);
        report.cleanup.processesStopped = true;
      } catch {
        report.cleanup.processesStopped = false;
      }
      const cleanup = assessCoverage(
        "cleanup",
        stepResult(
          c,
          "cleanup",
          await cleanupSteps(c, report.cleanup, service !== undefined),
        ),
      );
      report.gates[report.gates.findIndex((g) => g.id === "cleanup")] = cleanup;
    } else report.cleanup.processesStopped = true;
    report.finishedAt = new Date().toISOString();
  }
  return aggregateReport(report);
}
