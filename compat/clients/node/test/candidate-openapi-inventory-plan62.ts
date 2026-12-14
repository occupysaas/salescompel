// Plan 62 validation rule management: SalesCompel's own design.
const base = "/services/data/v65.0/candidate/validationRules";
export const plan62Sources: Record<string, string> = {
  [base]: "candidate",
  [base + "/{fullName}"]: "candidate",
  [base + "/check"]: "candidate",
  [base + "/test"]: "candidate",
};
export const plan62Expected = [
  [base, "get", "candidateValidationRulesList"],
  [base, "post", "candidateValidationRulesCreate"],
  [base + "/{fullName}", "get", "candidateValidationRulesGet"],
  [base + "/{fullName}", "patch", "candidateValidationRulesUpdate"],
  [base + "/{fullName}", "delete", "candidateValidationRulesDelete"],
  [base + "/check", "post", "candidateValidationRulesCheck"],
  [base + "/test", "post", "candidateValidationRulesTest"],
];
