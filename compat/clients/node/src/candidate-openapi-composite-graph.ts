// Plan 51 Composite Graph and Composite Batch operations. The label is the
// x-source value and follows docs/compat/plan-51-composite-graph-batch.md:
// documented (the public page was read), assumed (recalled, not read) or
// observed (seen on the wire). A label never carries a URL.
const base = "/services/data/v65.0";
export const compositeGraphOperations = [
  [
    base + "/composite/graph",
    "post",
    "candidateCompositeGraph",
    ["200"],
    "documented",
  ],
  [
    base + "/composite/batch",
    "post",
    "candidateCompositeBatch",
    ["200"],
    "documented",
  ],
] as const;

/** True when the operation is a Plan 51 one; throws when it breaks policy. */
export function compositeGraphPolicy(
  path: string,
  id: string,
  operation: Record<string, any>,
): boolean {
  const found = compositeGraphOperations.find(
    ([p, , i]) => p === path && i === id,
  );
  if (!found) return false;
  if (
    operation["x-source"] !== found[4] ||
    operation.security !== undefined ||
    !operation.responses["403"]
  )
    throw 0;
  return true;
}
