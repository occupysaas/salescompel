// Plan 80 email deliverability (candidate design).
const deliverability = "/services/data/v65.0/candidate/emailDeliverability";
const listEmails = "/services/data/v65.0/candidate/listEmails";
const plan80Source = "docs/compat/plan-80-email-deliverability.md";
export const plan80Sources: Record<string, string> = {
  [deliverability]: plan80Source,
  [listEmails]: plan80Source,
  [listEmails + "/{id}"]: plan80Source,
};
export const plan80Expected = [
  [deliverability, "get", "candidateEmailDeliverabilityGet"],
  [deliverability, "put", "candidateEmailDeliverabilityPut"],
  [listEmails, "get", "candidateListEmailsList"],
  [listEmails, "post", "candidateListEmailsCreate"],
  [listEmails + "/{id}", "get", "candidateListEmailsGet"],
];
