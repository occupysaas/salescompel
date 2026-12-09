// Plan 32 Bulk API 2.0 operations. The label is the x-source value and follows
// docs/compat/plan-32-bulk-api.md: observed on the wire, assumed (recalled or
// not seen), or candidate (SalesCompel's own design).
const jobs = "/services/data/v65.0/jobs";
export const bulkOperations = [
  [jobs + "/ingest", "post", "candidateBulkIngestCreate", ["200"], "observed"],
  [jobs + "/ingest", "get", "candidateBulkIngestList", ["200"], "observed"],
  [
    jobs + "/ingest/{jobId}",
    "get",
    "candidateBulkIngestInfo",
    ["200"],
    "observed",
  ],
  [
    jobs + "/ingest/{jobId}",
    "patch",
    "candidateBulkIngestSetState",
    ["200"],
    "observed",
  ],
  [
    jobs + "/ingest/{jobId}",
    "delete",
    "candidateBulkIngestDelete",
    ["204"],
    "observed",
  ],
  [
    jobs + "/ingest/{jobId}/batches",
    "put",
    "candidateBulkIngestUpload",
    ["201", "409", "413"],
    "observed",
  ],
  [
    jobs + "/ingest/{jobId}/successfulResults",
    "get",
    "candidateBulkIngestSuccessful",
    ["200", "204"],
    "observed",
  ],
  [
    jobs + "/ingest/{jobId}/failedResults",
    "get",
    "candidateBulkIngestFailed",
    ["200", "204"],
    "observed",
  ],
  [
    jobs + "/ingest/{jobId}/unprocessedrecords",
    "get",
    "candidateBulkIngestUnprocessed",
    ["200", "204"],
    "observed",
  ],
  [jobs + "/query", "post", "candidateBulkQueryCreate", ["200"], "observed"],
  [jobs + "/query", "get", "candidateBulkQueryList", ["200"], "observed"],
  [
    jobs + "/query/{jobId}",
    "get",
    "candidateBulkQueryInfo",
    ["200"],
    "observed",
  ],
  [
    jobs + "/query/{jobId}",
    "patch",
    "candidateBulkQuerySetState",
    ["200"],
    "observed",
  ],
  [
    jobs + "/query/{jobId}",
    "delete",
    "candidateBulkQueryDelete",
    ["204"],
    "observed",
  ],
  [
    jobs + "/query/{jobId}/results",
    "get",
    "candidateBulkQueryResults",
    ["200"],
    "observed",
  ],
] as const;

/** True when the operation is a Bulk one; throws when it breaks policy. */
export function bulkPolicy(
  path: string,
  id: string,
  operation: Record<string, any>,
): boolean {
  const found = bulkOperations.find(([p, , i]) => p === path && i === id);
  if (!found) return false;
  if (
    operation["x-source"] !== found[4] ||
    operation.security !== undefined ||
    !operation.responses["403"]
  )
    throw 0;
  return true;
}
