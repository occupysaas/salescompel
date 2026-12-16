// Plan 66 flow storage and activation for the Setup page (candidate design).
const base = "/services/data/v65.0/candidate/flows";
const flow = base + "/{apiName}";
export const flowOperations = [
  [base, "get", "candidateFlowsList", ["200"]],
  [flow, "get", "candidateFlowsGet", ["200"]],
  [
    flow + "/versions/{versionNumber}/activate",
    "post",
    "candidateFlowsActivate",
    ["200", "409"],
  ],
  [flow + "/deactivate", "post", "candidateFlowsDeactivate", ["200"]],
] as const;

export function candidateFlowSource(path: string, id: string) {
  return flowOperations.some(
    ([p, , operation]) => p === path && operation === id,
  );
}
