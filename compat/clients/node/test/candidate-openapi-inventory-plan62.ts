// Plan 62 validation rule management: SalesCompel's own design.
const base = "/services/data/v65.0/candidate/validationRules";
const fields = "/services/data/v65.0/candidate/formulaFields";
export const plan62Sources: Record<string, string> = {
  [base]: "candidate",
  [base + "/{fullName}"]: "candidate",
  [base + "/check"]: "candidate",
  [base + "/test"]: "candidate",
  // Plan 61 formula field management: SalesCompel's own design.
  [fields]: "candidate",
  [fields + "/{fullName}"]: "candidate",
  [fields + "/check"]: "candidate",
};
export const plan62Expected = [
  [base, "get", "candidateValidationRulesList"],
  [base, "post", "candidateValidationRulesCreate"],
  [base + "/{fullName}", "get", "candidateValidationRulesGet"],
  [base + "/{fullName}", "patch", "candidateValidationRulesUpdate"],
  [base + "/{fullName}", "delete", "candidateValidationRulesDelete"],
  [base + "/check", "post", "candidateValidationRulesCheck"],
  [base + "/test", "post", "candidateValidationRulesTest"],
  [fields, "get", "candidateFormulaFieldsList"],
  [fields, "post", "candidateFormulaFieldsCreate"],
  [fields + "/{fullName}", "get", "candidateFormulaFieldsGet"],
  [fields + "/{fullName}", "patch", "candidateFormulaFieldsUpdate"],
  [fields + "/{fullName}", "delete", "candidateFormulaFieldsDelete"],
  [fields + "/check", "post", "candidateFormulaFieldsCheck"],
];
