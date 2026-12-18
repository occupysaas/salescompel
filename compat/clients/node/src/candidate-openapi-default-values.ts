// Plan 64 default-value formulas: the candidate read of an object's
// evaluated defaults, which pre-fills the app's new-record form.
export const defaultValueOperations = [
  [
    "/services/data/v65.0/candidate/sobjects/{object}/defaultValues",
    "get",
    "candidateDefaultValues",
    ["200"],
  ],
] as const;

export function candidateDefaultValueSource(path: string, id: string) {
  return defaultValueOperations.some(
    ([p, , operation]) => p === path && operation === id,
  );
}
