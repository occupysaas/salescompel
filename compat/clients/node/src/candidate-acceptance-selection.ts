import type { GateID } from "./candidate-acceptance-ids.ts";
import { goCoverage } from "./candidate-acceptance-go-coverage.ts";
import { isGoGate } from "./candidate-acceptance-go-shards.ts";

export interface Selection {
  goPackages?: string[];
  /** How many Go shards share goPackages. */
  goShards?: number;
  goSkip?: string;
  playwrightSkip?: string;
}

// An empty or whitespace-only variable means unset.
function present(value: string | undefined) {
  return value?.trim() ? value : undefined;
}

export function readSelection(env: NodeJS.ProcessEnv): Selection {
  const shards = present(env.SC_GO_SHARDS);
  if (shards && !/^[1-9][0-9]?$/.test(shards)) throw new Error("PREREQUISITE");
  return {
    goPackages: present(env.SC_GO_PACKAGES)?.split(/\s+/).filter(Boolean),
    goShards: shards ? Number(shards) : undefined,
    goSkip: present(env.SC_GO_SKIP),
    playwrightSkip: present(env.SC_PLAYWRIGHT_SKIP),
  };
}

export function playwrightArgs(files: string[], skip?: string) {
  return [
    "--prefix",
    "web",
    "run",
    "test:e2e",
    ...(files.length || skip ? ["--", ...files] : []),
    ...(skip ? ["--grep-invert", skip] : []),
  ];
}

export function selectedCoverage(
  gate: GateID,
  required: readonly string[],
  selection: Selection,
) {
  const { goSkip, playwrightSkip } = selection;
  if (isGoGate(gate)) {
    const skip = goSkip && new RegExp(goSkip);
    return goCoverage(gate, selection).filter(
      (name) => name === "go/vet" || !skip || !skip.test(name),
    );
  }
  if ((gate === "preview" || gate === "connected-browser") && playwrightSkip) {
    const skip = new RegExp(playwrightSkip);
    return required.filter((name) => !skip.test(name));
  }
  return [...required];
}
