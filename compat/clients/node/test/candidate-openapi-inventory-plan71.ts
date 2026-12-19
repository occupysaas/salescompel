// Plan 71 flow run log and error emails: SalesCompel's own design.
const failures = "/services/data/v65.0/candidate/flowFailures";
const failure = failures + "/{id}";
const errorEmail = "/services/data/v65.0/candidate/flowErrorEmail";
export const plan71Sources: Record<string, string> = {
  [failures]: "candidate",
  [failure]: "candidate",
  [errorEmail]: "candidate",
};
export const plan71Expected = [
  [failures, "get", "candidateFlowFailuresList"],
  [failure, "get", "candidateFlowFailuresGet"],
  [failure, "delete", "candidateFlowFailuresDelete"],
  [errorEmail, "get", "candidateFlowErrorEmailGet"],
  [errorEmail, "put", "candidateFlowErrorEmailPut"],
];
