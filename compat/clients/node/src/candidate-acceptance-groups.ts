import {
  gateIDs,
  type GateID,
  type Scope,
} from "./candidate-acceptance-contract.ts";
export const groupIDs = [
  "database",
  "lab",
  "web",
  "clients",
  "api",
  "browser",
] as const;
export type GroupID = (typeof groupIDs)[number];
export const acceptanceGroups: Record<GroupID, readonly GateID[]> = {
  database: ["database"],
  lab: ["lab"],
  web: ["web", "preview"],
  clients: ["jsforce", "python", "cli"],
  api: ["oauth", "schema", "restart"],
  browser: ["connected-browser"],
};
export function groupOf(gate: GateID): GroupID | null {
  return groupIDs.find((g) => acceptanceGroups[g].includes(gate)) ?? null;
}
export function validateGroups(groups = acceptanceGroups): void {
  const members = groupIDs.flatMap((g) => groups[g]);
  if (
    members.some(
      (id) => !gateIDs.includes(id) || id === "bindings" || id === "cleanup",
    ) ||
    gateIDs.some(
      (id) =>
        id !== "bindings" &&
        id !== "cleanup" &&
        members.filter((x) => x === id).length !== 1,
    )
  )
    throw new Error("COVERAGE");
}
export function groupGates(g: GroupID): GateID[] {
  if (!groupIDs.includes(g)) throw new Error("RESULT");
  validateGroups();
  return ["bindings", ...acceptanceGroups[g], "cleanup"];
}
export function includesGate(
  scope: Scope,
  group: GroupID | undefined,
  id: GateID,
): boolean {
  if (scope === "group") {
    if (!group) throw new Error("RESULT");
    return groupGates(group).includes(id);
  }
  return (
    scope === "full" || !["database", "lab", "web", "preview"].includes(id)
  );
}
export function needsServer(group?: GroupID): boolean {
  return (
    group === undefined || ["web", "clients", "api", "browser"].includes(group)
  );
}
