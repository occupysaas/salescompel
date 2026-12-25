// Plan 91 Bulk API 1.0: ten operations under /services/async/65.0/
// (docs/compat/plan-91-bulk-api-1.md). The guide has no job listing.
const job = "/services/async/65.0/job";
export const plan91Expected = [
  [job, "post", "candidateBulk1JobCreate"],
  [job + "/{jobId}", "get", "candidateBulk1JobGet"],
  [job + "/{jobId}", "post", "candidateBulk1JobUpdate"],
  [job + "/{jobId}", "delete", "candidateBulk1JobDelete"],
  [job + "/{jobId}/batch", "get", "candidateBulk1BatchList"],
  [job + "/{jobId}/batch", "post", "candidateBulk1BatchCreate"],
  [job + "/{jobId}/batch/{batchId}", "get", "candidateBulk1BatchGet"],
  [
    job + "/{jobId}/batch/{batchId}/request",
    "get",
    "candidateBulk1BatchRequest",
  ],
  [job + "/{jobId}/batch/{batchId}/result", "get", "candidateBulk1BatchResult"],
  [
    job + "/{jobId}/batch/{batchId}/result/{resultId}",
    "get",
    "candidateBulk1BatchResultOne",
  ],
];
