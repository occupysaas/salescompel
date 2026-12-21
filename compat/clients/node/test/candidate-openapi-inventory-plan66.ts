// Plan 66 flow storage and activation, and the scheduled work of a flow or
// process (Plans 70 and 74): SalesCompel's own design.
const base = "/services/data/v65.0/candidate/flows";
const flow = base + "/{apiName}";
const activate = flow + "/versions/{versionNumber}/activate";
const deactivate = flow + "/deactivate";
const scheduled = flow + "/scheduled";
const scheduledItem = scheduled + "/{itemId}";
export const plan66Sources: Record<string, string> = {
  [base]: "candidate",
  [flow]: "candidate",
  [activate]: "candidate",
  [deactivate]: "candidate",
  [scheduled]: "candidate",
  [scheduledItem]: "candidate",
};
export const plan66Expected = [
  [base, "get", "candidateFlowsList"],
  [flow, "get", "candidateFlowsGet"],
  [activate, "post", "candidateFlowsActivate"],
  [deactivate, "post", "candidateFlowsDeactivate"],
  [scheduled, "get", "candidateFlowsScheduledList"],
  [scheduledItem, "delete", "candidateFlowsScheduledDelete"],
];
