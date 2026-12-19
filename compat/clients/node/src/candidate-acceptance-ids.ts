export const gateIDs = [
  "bindings",
  "database",
  "platform-1",
  "platform-2",
  "platform-3",
  "platform-4",
  "lab",
  "web",
  "jsforce",
  "python",
  "cli",
  "oauth",
  "schema",
  "restart",
  "connected-browser",
  "preview",
  "cleanup",
] as const;
export type GateID = (typeof gateIDs)[number];
export type Scope = "full" | "candidate-only" | "group";

export const groupIDs = [
  "database",
  "platform-1",
  "platform-2",
  "platform-3",
  "platform-4",
  "lab",
  "web",
  "clients",
  "api",
  "browser",
] as const;
export type GroupID = (typeof groupIDs)[number];
