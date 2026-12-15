// Plan 63 roll-up summary fields: the candidate listing of an object's
// roll-ups with their definition and calculation status.
export const rollupOperations = [
  [
    "/services/data/v65.0/candidate/sobjects/{object}/rollups",
    "get",
    "candidateRollups",
    ["200"],
  ],
] as const;

export function candidateRollupSource(path: string, id: string) {
  return rollupOperations.some(
    ([p, , operation]) => p === path && operation === id,
  );
}
