// Plan 62 validation rule management for the Setup page (candidate design).
const base = "/services/data/v65.0/candidate/validationRules";
export const validationRuleOperations = [
  [base, "get", "candidateValidationRulesList", ["200"]],
  [base, "post", "candidateValidationRulesCreate", ["201"]],
  [base + "/{fullName}", "get", "candidateValidationRulesGet", ["200"]],
  [base + "/{fullName}", "patch", "candidateValidationRulesUpdate", ["200"]],
  [base + "/{fullName}", "delete", "candidateValidationRulesDelete", ["204"]],
  [base + "/check", "post", "candidateValidationRulesCheck", ["200"]],
  [base + "/test", "post", "candidateValidationRulesTest", ["200", "503"]],
] as const;

export function candidateValidationRuleSource(path: string, id: string) {
  return validationRuleOperations.some(
    ([p, , operation]) => p === path && operation === id,
  );
}
