// Plan 66 flow storage and activation: SalesCompel's own design.
const base = "/services/data/v65.0/candidate/flows";
const flow = base + "/{apiName}";
const activate = flow + "/versions/{versionNumber}/activate";
const deactivate = flow + "/deactivate";
export const plan66Sources: Record<string, string> = {
  [base]: "candidate",
  [flow]: "candidate",
  [activate]: "candidate",
  [deactivate]: "candidate",
};
export const plan66Expected = [
  [base, "get", "candidateFlowsList"],
  [flow, "get", "candidateFlowsGet"],
  [activate, "post", "candidateFlowsActivate"],
  [deactivate, "post", "candidateFlowsDeactivate"],
];
