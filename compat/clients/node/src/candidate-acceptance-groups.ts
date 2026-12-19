import {
  gateIDs,
  groupIDs,
  type GateID,
  type Scope,
  type GroupID,
} from "./candidate-acceptance-ids.ts";
import { isPlatformGate } from "./candidate-acceptance-platform.ts";
export { groupIDs, type GroupID } from "./candidate-acceptance-ids.ts";
export const acceptanceGroups: Record<GroupID, readonly GateID[]> = {
  database: ["database"],
  "platform-1": ["platform-1"],
  "platform-2": ["platform-2"],
  "platform-3": ["platform-3"],
  "platform-4": ["platform-4"],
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
  return scopeGates(scope, group).includes(id);
}
export function needsServer(group?: GroupID): boolean {
  return (
    group === undefined || ["web", "clients", "api", "browser"].includes(group)
  );
}

export const scopeGates = (s: Scope, group?: GroupID) =>
  s === "group"
    ? groupGates(group!)
    : s === "full"
      ? gateIDs
      : gateIDs.filter(
          (id) =>
            !["database", "lab", "web", "preview"].includes(id) &&
            !isPlatformGate(id),
        );
