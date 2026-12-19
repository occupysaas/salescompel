import type { GateID } from "./candidate-acceptance-ids.ts";
import { databaseCoverageByPackage } from "./candidate-acceptance-database-coverage.ts";
import { isPlatformGate } from "./candidate-acceptance-platform.ts";

export const platformPackage = "salescompel/internal/platform";

export interface Selection {
  goPackages?: string[];
  goSkip?: string;
  playwrightSkip?: string;
}

// An empty or whitespace-only variable means unset.
function present(value: string | undefined) {
  return value?.trim() ? value : undefined;
}

export function readSelection(env: NodeJS.ProcessEnv): Selection {
  return {
    goPackages: present(env.SC_GO_PACKAGES)?.split(/\s+/).filter(Boolean),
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
  const { goPackages, goSkip, playwrightSkip } = selection;
  if (gate === "database" || isPlatformGate(gate)) {
    const omitted = new Set<string>();
    if (gate === "database" && goPackages) {
      for (const [pkg, names] of Object.entries(databaseCoverageByPackage))
        if (!goPackages.includes(pkg))
          for (const name of names) omitted.add(name);
    }
    if (
      isPlatformGate(gate) &&
      goPackages &&
      !goPackages.includes(platformPackage)
    )
      return [];
    const skip = goSkip && new RegExp(goSkip);
    return required.filter(
      (name) =>
        !omitted.has(name) &&
        (name === "database/vet" || !skip || !skip.test(name)),
    );
  }
  if ((gate === "preview" || gate === "connected-browser") && playwrightSkip) {
    const skip = new RegExp(playwrightSkip);
    return required.filter((name) => !skip.test(name));
  }
  return [...required];
}
