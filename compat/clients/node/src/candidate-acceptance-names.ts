export const candidateNames = [
  "candidate/openapi/traffic",
  "candidate/composite/atomic",
  "candidate/composite/partial",
  "candidate/collections/jsforce",
  "candidate/composite/graph",
  "candidate/composite/tree",
  "candidate/composite/batch",
  "candidate/foundation/decisions",
  "candidate/jsforce/core",
  "candidate/jsforce/policy",
  "candidate/jsforce/isolation",
];

export function candidateNodeTestArgs(
  reporterPath: string,
  reportPath: string,
): string[] {
  return [
    "--import",
    "tsx",
    "--test",
    "--test-reporter=" + reporterPath,
    "--test-reporter-destination=" + reportPath,
    "test/candidate.test.ts",
    "test/candidate-openapi.test.ts",
    "test/candidate-composite.test.ts",
    "test/candidate-collections.test.ts",
    "test/candidate-composite-graph.test.ts",
    "test/candidate-composite-tree.test.ts",
    "test/candidate-composite-batch.test.ts",
    "test/candidate-foundation.test.ts",
  ];
}
