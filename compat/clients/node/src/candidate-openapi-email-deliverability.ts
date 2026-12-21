// Plan 80: the organization's email access level.
const deliverability = "/services/data/v65.0/candidate/emailDeliverability";
export const deliverabilitySource =
  "docs/compat/plan-80-email-deliverability.md";
export const deliverabilityOperations = [
  [deliverability, "get", "candidateEmailDeliverabilityGet", ["200"]],
  [deliverability, "put", "candidateEmailDeliverabilityPut", ["200"]],
] as const;

export function isDeliverabilityOperation(path: string, id: string) {
  return deliverabilityOperations.some(
    ([p, , operation]) => p === path && operation === id,
  );
}
