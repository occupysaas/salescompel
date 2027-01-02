// Plan 98 entries of the acceptance contract, kept apart so that
// candidate-acceptance-contract.ts stays small. The outbound message steps run
// in the oauth gate right after the external service steps of Plan 105
// (candidate-outbound-message-steps.ts).
export const outboundMessageSteps = [
  "outbound-messages/deploy",
  "outbound-messages/wsdl",
  "outbound-messages/delivered",
  "outbound-messages/retry",
  "outbound-messages/retrieve",
  "outbound-messages/delete",
];
