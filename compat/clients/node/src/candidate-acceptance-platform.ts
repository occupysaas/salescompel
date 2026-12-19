// internal/platform holds most of the suite's time in one Go package, so its
// tests are split over several groups, each with its own database. A hash of
// the test's name picks the group: every test, new ones included, belongs to
// exactly one, with no list to keep up to date.
export const platformGates = [
  "platform-1",
  "platform-2",
  "platform-3",
  "platform-4",
] as const;
export type PlatformGate = (typeof platformGates)[number];

export function isPlatformGate(id: string | undefined): id is PlatformGate {
  return platformGates.some((g) => g === id);
}

// FNV-1a, 32 bits.
export function platformGateOf(test: string): PlatformGate {
  let h = 0x811c9dc5;
  for (const b of Buffer.from(test)) h = Math.imul(h ^ b, 0x01000193) >>> 0;
  return platformGates[h % platformGates.length];
}

// listedTests reads the top-level names `go test -list .` prints.
export function listedTests(text: string): string[] {
  return text.split("\n").filter((l) => /^(Test|Example|Fuzz)\w*$/.test(l));
}
