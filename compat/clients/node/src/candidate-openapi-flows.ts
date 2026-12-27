// Flow setup, failure logging and signed-in screen flow operations (candidate design).
const base = "/services/data/v65.0/candidate/flows";
const flow = base + "/{apiName}";
const scheduled = flow + "/scheduled";
const failures = "/services/data/v65.0/candidate/flowFailures";
const errorEmail = "/services/data/v65.0/candidate/flowErrorEmail";
const screens = "/services/data/v65.0/candidate/screenFlows";
const runs = screens + "/-/runs";
const run = runs + "/{id}";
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
  [scheduled, "get", "candidateFlowsScheduledList", ["200"]],
  [
    scheduled + "/{itemId}",
    "delete",
    "candidateFlowsScheduledDelete",
    ["204", "409"],
  ],
  [screens, "get", "candidateScreenFlowsList", ["200"]],
  [
    screens + "/{name}/runs",
    "post",
    "candidateScreenFlowsStart",
    ["201", "409"],
  ],
  [runs, "get", "candidateScreenFlowsPaused", ["200"]],
  [run, "get", "candidateScreenFlowsGet", ["200", "409"]],
  [run, "delete", "candidateScreenFlowsDiscard", ["204", "409"]],
  [run + "/next", "post", "candidateScreenFlowsNext", ["200", "409"]],
  [run + "/previous", "post", "candidateScreenFlowsPrevious", ["200", "409"]],
  [run + "/pause", "post", "candidateScreenFlowsPause", ["200", "409"]],
  [run + "/resume", "post", "candidateScreenFlowsResume", ["200", "409"]],
  [run + "/lookup", "get", "candidateScreenFlowsLookup", ["200", "409"]],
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
