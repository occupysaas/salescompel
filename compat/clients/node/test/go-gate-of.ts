import { goGates } from "../src/candidate-acceptance-go-shards.ts";
import { requiredCoverage } from "../src/candidate-acceptance-contract.ts";

/** The Go gate that must report test; throws when none requires it. */
export function goGateOf(name: string) {
  const gate = goGates.find((g) => requiredCoverage[g].includes(name));
  if (!gate) throw new Error(`no Go gate requires ${name}`);
  return gate;
}
