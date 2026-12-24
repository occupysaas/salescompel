import { goGates, type GoGate } from "./candidate-acceptance-go-shards.ts";

const otherGates = [
  "lab",
  "web",
  "jsforce",
  "python",
  "cli",
  "oauth",
  "data",
  "schema",
  "restart",
  "connected-browser",
  "preview",
] as const;
export type GateID =
  "bindings" | GoGate | (typeof otherGates)[number] | "cleanup";
export const gateIDs: readonly GateID[] = [
  "bindings",
  ...goGates,
  ...otherGates,
  "cleanup",
];
export type Scope = "full" | "candidate-only" | "group";

const otherGroups = [
  "lab",
  "web",
  "clients",
  "api",
  "data",
  "browser",
] as const;
export type GroupID = GoGate | (typeof otherGroups)[number];
export const groupIDs: readonly GroupID[] = [...goGates, ...otherGroups];
