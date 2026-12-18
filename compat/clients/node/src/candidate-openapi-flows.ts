// Plan 66 flow storage and activation, and the Plan 71 run log and error
// emails, for the Setup page (candidate design).
const base = "/services/data/v65.0/candidate/flows";
const flow = base + "/{apiName}";
const failures = "/services/data/v65.0/candidate/flowFailures";
const errorEmail = "/services/data/v65.0/candidate/flowErrorEmail";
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
  [failures, "get", "candidateFlowFailuresList", ["200"]],
  [failures + "/{id}", "get", "candidateFlowFailuresGet", ["200"]],
  [failures + "/{id}", "delete", "candidateFlowFailuresDelete", ["204"]],
  [errorEmail, "get", "candidateFlowErrorEmailGet", ["200"]],
  [errorEmail, "put", "candidateFlowErrorEmailPut", ["200"]],
] as const;

export function candidateFlowSource(path: string, id: string) {
  return flowOperations.some(
    ([p, , operation]) => p === path && operation === id,
  );
}
