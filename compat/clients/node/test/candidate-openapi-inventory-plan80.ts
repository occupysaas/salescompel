// Plan 80 email deliverability (candidate design).
const deliverability = "/services/data/v65.0/candidate/emailDeliverability";
export const plan80Sources: Record<string, string> = {
  [deliverability]: "docs/compat/plan-80-email-deliverability.md",
};
export const plan80Expected = [
  [deliverability, "get", "candidateEmailDeliverabilityGet"],
  [deliverability, "put", "candidateEmailDeliverabilityPut"],
];
