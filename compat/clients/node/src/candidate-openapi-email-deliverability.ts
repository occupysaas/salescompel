// Plan 80: the organization's email access level and list email.
const deliverability = "/services/data/v65.0/candidate/emailDeliverability";
const listEmails = "/services/data/v65.0/candidate/listEmails";
export const deliverabilitySource =
  "docs/compat/plan-80-email-deliverability.md";
export const deliverabilityOperations = [
  [deliverability, "get", "candidateEmailDeliverabilityGet", ["200"]],
  [deliverability, "put", "candidateEmailDeliverabilityPut", ["200"]],
  [listEmails, "get", "candidateListEmailsList", ["200"]],
  [listEmails, "post", "candidateListEmailsCreate", ["201"]],
  [listEmails + "/{id}", "get", "candidateListEmailsGet", ["200"]],
] as const;

export function isDeliverabilityOperation(path: string, id: string) {
  return deliverabilityOperations.some(
    ([p, , operation]) => p === path && operation === id,
  );
}
