// Plan 75 approval processes: the documented Process Approvals resource.
const approvals = "/services/data/v65.0/process/approvals";
export const plan75Sources: Record<string, string> = {
  [approvals]: "docs/compat/plan-75-approval-processes.md",
};
export const plan75Expected = [
  [approvals, "get", "candidateProcessApprovalsList"],
  [approvals, "post", "candidateProcessApprovalsRequest"],
];
