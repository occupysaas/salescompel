const base = "/services/data/v65.0/candidate/workflowRules";
const rule = base + "/{id}";
const activate = rule + "/activate";
const deactivate = rule + "/deactivate";
const item = rule + "/items/{itemId}";
export const plan73Sources: Record<string, string> = {
  [base]: "candidate",
  [rule]: "candidate",
  [activate]: "candidate",
  [deactivate]: "candidate",
  [item]: "candidate",
};
export const plan73Expected = [
  [base, "get", "candidateWorkflowRulesList"],
  [rule, "get", "candidateWorkflowRulesGet"],
  [activate, "post", "candidateWorkflowRulesActivate"],
  [deactivate, "post", "candidateWorkflowRulesDeactivate"],
  [item, "delete", "candidateWorkflowRulesDeleteItem"],
];
