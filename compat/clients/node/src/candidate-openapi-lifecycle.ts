// Plan 30 record lifecycle operations. The label is the x-source value and
// follows docs/compat/plan-30-record-lifecycle.md: observed on the wire,
// assumed (recalled, not captured) or candidate (SalesCompel's own design).
const base = "/services/data/v65.0";
export const lifecycleSoapPath = "/services/Soap/u/65.0";
export const lifecycleOperations = [
  [base + "/queryAll", "get", "candidateQueryAll", ["200"], "observed"],
  [
    base + "/queryAll/{locator}",
    "get",
    "candidateQueryAllMore",
    ["200"],
    "observed",
  ],
  [
    base + "/sobjects/{object}/updated",
    "get",
    "candidateUpdated",
    ["200"],
    "observed",
  ],
  [
    base + "/sobjects/{object}/deleted",
    "get",
    "candidateDeleted",
    ["200"],
    "observed",
  ],
  [base + "/limits", "get", "candidateLimits", ["200"], "observed"],
  [lifecycleSoapPath, "post", "candidatePartnerSoap", ["200"], "assumed"],
  [
    base + "/candidate/recyclebin",
    "get",
    "candidateRecycleBinList",
    ["200"],
    "candidate",
  ],
  [
    base + "/candidate/recyclebin/undelete",
    "post",
    "candidateRecycleBinUndelete",
    ["200"],
    "candidate",
  ],
  [
    base + "/candidate/recyclebin/empty",
    "post",
    "candidateRecycleBinEmpty",
    ["200"],
    "candidate",
  ],
] as const;

/** True when the operation is a lifecycle one; throws when it breaks policy. */
export function lifecyclePolicy(
  path: string,
  id: string,
  operation: Record<string, any>,
): boolean {
  const found = lifecycleOperations.find(([p, , i]) => p === path && i === id);
  if (!found) return false;
  const soap = path === lifecycleSoapPath;
  if (
    operation["x-source"] !== found[4] ||
    JSON.stringify(operation.security) !== (soap ? "[]" : undefined) ||
    (!soap && !operation.responses["403"])
  )
    throw 0;
  return true;
}
