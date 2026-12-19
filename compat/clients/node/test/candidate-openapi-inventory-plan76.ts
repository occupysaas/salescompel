// Plan 76 Lead assignment rules: SalesCompel's own design.
const base = "/services/data/v65.0/candidate/assignmentRules";
const rule = base + "/{ruleId}";
const activate = rule + "/activate";
const deactivate = rule + "/deactivate";
const checkbox = base + "/checkbox";
export const plan76Sources: Record<string, string> = {
  [base]: "candidate",
  [rule]: "candidate",
  [activate]: "candidate",
  [deactivate]: "candidate",
  [checkbox]: "candidate",
};
export const plan76Expected = [
  [base, "get", "candidateAssignmentRulesList"],
  [rule, "get", "candidateAssignmentRulesGet"],
  [activate, "post", "candidateAssignmentRulesActivate"],
  [deactivate, "post", "candidateAssignmentRulesDeactivate"],
  [checkbox, "get", "candidateAssignmentRulesCheckbox"],
];
