// Plan 62 validation rule management for the Setup page (candidate design).
const base = "/services/data/v65.0/candidate/validationRules";
// Plan 61 formula field management for the Setup page (candidate design).
const fields = "/services/data/v65.0/candidate/formulaFields";
export const validationRuleOperations = [
  [base, "get", "candidateValidationRulesList", ["200"]],
  [base, "post", "candidateValidationRulesCreate", ["201"]],
  [base + "/{fullName}", "get", "candidateValidationRulesGet", ["200"]],
  [base + "/{fullName}", "patch", "candidateValidationRulesUpdate", ["200"]],
  [base + "/{fullName}", "delete", "candidateValidationRulesDelete", ["204"]],
  [base + "/check", "post", "candidateValidationRulesCheck", ["200"]],
  [base + "/test", "post", "candidateValidationRulesTest", ["200", "503"]],
  [fields, "get", "candidateFormulaFieldsList", ["200"]],
  [fields, "post", "candidateFormulaFieldsCreate", ["201"]],
  [fields + "/{fullName}", "get", "candidateFormulaFieldsGet", ["200"]],
  [fields + "/{fullName}", "patch", "candidateFormulaFieldsUpdate", ["200"]],
  [fields + "/{fullName}", "delete", "candidateFormulaFieldsDelete", ["204"]],
  [fields + "/check", "post", "candidateFormulaFieldsCheck", ["200"]],
] as const;

export function candidateValidationRuleSource(path: string, id: string) {
  return validationRuleOperations.some(
    ([p, , operation]) => p === path && operation === id,
  );
}
