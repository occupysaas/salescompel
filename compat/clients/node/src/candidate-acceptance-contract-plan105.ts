// Plan 105 entries of the acceptance contract, kept apart so that
// candidate-acceptance-contract.ts stays small. The External Service steps
// run in the oauth gate right after the credentials steps of Plan 104
// (candidate-external-services-steps.ts).
export const externalServiceSteps = [
  "external-services/deploy",
  "external-services/retrieve",
  "external-services/flow-callout",
  "external-services/dry-run",
];
