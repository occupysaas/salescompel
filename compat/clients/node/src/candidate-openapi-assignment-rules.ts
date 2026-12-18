// Plan 76 Lead assignment rules for the Setup page and the Lead form's
// checkbox (candidate design).
const base = "/services/data/v65.0/candidate/assignmentRules";
const rule = base + "/{ruleId}";
const activate = rule + "/activate";
const deactivate = rule + "/deactivate";
const checkbox = base + "/checkbox";
export const assignmentRuleOperations = [
  [base, "get", "candidateAssignmentRulesList", ["200"]],
  [rule, "get", "candidateAssignmentRulesGet", ["200"]],
  [activate, "post", "candidateAssignmentRulesActivate", ["200", "409"]],
  [deactivate, "post", "candidateAssignmentRulesDeactivate", ["200"]],
  [checkbox, "get", "candidateAssignmentRulesCheckbox", ["200"]],
] as const;

export function candidateAssignmentRuleSource(path: string, id: string) {
  return assignmentRuleOperations.some(
    ([p, , operation]) => p === path && operation === id,
  );
}
