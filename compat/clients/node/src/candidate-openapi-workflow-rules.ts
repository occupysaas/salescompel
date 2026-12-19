const base = "/services/data/v65.0/candidate/workflowRules";
const rule = base + "/{id}";
const activate = rule + "/activate";
const deactivate = rule + "/deactivate";
const item = rule + "/items/{itemId}";
export const workflowRuleOperations = [
  [base, "get", "candidateWorkflowRulesList", ["200"]],
  [rule, "get", "candidateWorkflowRulesGet", ["200"]],
  [activate, "post", "candidateWorkflowRulesActivate", ["200", "409"]],
  [deactivate, "post", "candidateWorkflowRulesDeactivate", ["200"]],
  [item, "delete", "candidateWorkflowRulesDeleteItem", ["204", "409"]],
] as const;

export function candidateWorkflowRuleSource(path: string, id: string) {
  return workflowRuleOperations.some(
    ([p, , operation]) => p === path && operation === id,
  );
}
