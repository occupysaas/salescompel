// Plan 75 approval processes: the documented Process Approvals resource,
// sourced from the plan's compatibility record.
const approvals = "/services/data/v65.0/process/approvals";
export const approvalSource = "docs/compat/plan-75-approval-processes.md";
export const approvalOperations = [
  [approvals, "get", "candidateProcessApprovalsList", ["200"]],
  [approvals, "post", "candidateProcessApprovalsRequest", ["200"]],
] as const;

export function candidateApprovalOperation(path: string, id: string) {
  return approvalOperations.some(
    ([p, , operation]) => p === path && operation === id,
  );
}
