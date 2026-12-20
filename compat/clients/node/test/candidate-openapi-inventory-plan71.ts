// Plan 71 failure logging and Plan 72 screen flow runs (candidate design).
const failures = "/services/data/v65.0/candidate/flowFailures";
const failure = failures + "/{id}";
const errorEmail = "/services/data/v65.0/candidate/flowErrorEmail";
const screens = "/services/data/v65.0/candidate/screenFlows";
const runs = screens + "/-/runs";
const run = runs + "/{id}";
export const plan71Sources: Record<string, string> = {
  [screens]: "candidate",
  [screens + "/{name}/runs"]: "candidate",
  [runs]: "candidate",
  [run]: "candidate",
  [run + "/next"]: "candidate",
  [run + "/previous"]: "candidate",
  [run + "/pause"]: "candidate",
  [run + "/resume"]: "candidate",
  [run + "/lookup"]: "candidate",
  [failures]: "candidate",
  [failure]: "candidate",
  [errorEmail]: "candidate",
};
export const plan71Expected = [
  [screens, "get", "candidateScreenFlowsList"],
  [screens + "/{name}/runs", "post", "candidateScreenFlowsStart"],
  [runs, "get", "candidateScreenFlowsPaused"],
  [run, "get", "candidateScreenFlowsGet"],
  [run, "delete", "candidateScreenFlowsDiscard"],
  [run + "/next", "post", "candidateScreenFlowsNext"],
  [run + "/previous", "post", "candidateScreenFlowsPrevious"],
  [run + "/pause", "post", "candidateScreenFlowsPause"],
  [run + "/resume", "post", "candidateScreenFlowsResume"],
  [run + "/lookup", "get", "candidateScreenFlowsLookup"],
  [failures, "get", "candidateFlowFailuresList"],
  [failure, "get", "candidateFlowFailuresGet"],
  [failure, "delete", "candidateFlowFailuresDelete"],
  [errorEmail, "get", "candidateFlowErrorEmailGet"],
  [errorEmail, "put", "candidateFlowErrorEmailPut"],
];
