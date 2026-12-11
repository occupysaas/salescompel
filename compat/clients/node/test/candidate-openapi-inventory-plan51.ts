// Plan 51 operations and their x-source labels
// (docs/compat/plan-51-composite-graph-batch.md).
const base = "/services/data/v65.0";
export const plan51Sources: Record<string, string> = {
  [base + "/composite/graph"]: "documented",
  [base + "/composite/batch"]: "documented",
};
export const plan51Expected = [
  [base + "/composite/graph", "post", "candidateCompositeGraph"],
  [base + "/composite/batch", "post", "candidateCompositeBatch"],
];
