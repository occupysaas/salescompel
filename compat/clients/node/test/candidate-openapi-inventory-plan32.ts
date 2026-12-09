// Plan 32 operations and their x-source labels (docs/compat/plan-32-bulk-api.md).
const jobs = "/services/data/v65.0/jobs";
export const plan32Sources: Record<string, string> = {
  [jobs + "/ingest"]: "observed",
  [jobs + "/ingest/{jobId}"]: "observed",
  [jobs + "/ingest/{jobId}/batches"]: "observed",
  [jobs + "/ingest/{jobId}/successfulResults"]: "observed",
  [jobs + "/ingest/{jobId}/failedResults"]: "observed",
  [jobs + "/ingest/{jobId}/unprocessedrecords"]: "observed",
  [jobs + "/query"]: "observed",
  [jobs + "/query/{jobId}"]: "observed",
  [jobs + "/query/{jobId}/results"]: "observed",
};
export const plan32Expected = [
  [jobs + "/ingest", "post", "candidateBulkIngestCreate"],
  [jobs + "/ingest", "get", "candidateBulkIngestList"],
  [jobs + "/ingest/{jobId}", "get", "candidateBulkIngestInfo"],
  [jobs + "/ingest/{jobId}", "patch", "candidateBulkIngestSetState"],
  [jobs + "/ingest/{jobId}", "delete", "candidateBulkIngestDelete"],
  [jobs + "/ingest/{jobId}/batches", "put", "candidateBulkIngestUpload"],
  [
    jobs + "/ingest/{jobId}/successfulResults",
    "get",
    "candidateBulkIngestSuccessful",
  ],
  [jobs + "/ingest/{jobId}/failedResults", "get", "candidateBulkIngestFailed"],
  [
    jobs + "/ingest/{jobId}/unprocessedrecords",
    "get",
    "candidateBulkIngestUnprocessed",
  ],
  [jobs + "/query", "post", "candidateBulkQueryCreate"],
  [jobs + "/query", "get", "candidateBulkQueryList"],
  [jobs + "/query/{jobId}", "get", "candidateBulkQueryInfo"],
  [jobs + "/query/{jobId}", "patch", "candidateBulkQuerySetState"],
  [jobs + "/query/{jobId}", "delete", "candidateBulkQueryDelete"],
  [jobs + "/query/{jobId}/results", "get", "candidateBulkQueryResults"],
];
