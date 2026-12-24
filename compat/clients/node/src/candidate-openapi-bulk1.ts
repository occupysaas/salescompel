// Bulk API 1.0 operations (Plan 91), from the public Bulk API Developer
// Guide. The paths and methods mirror api/candidate-openapi.yaml.
export const bulk1Operations: readonly (readonly [
  string,
  string,
  string,
  readonly string[],
])[] = [
  ["/services/async/65.0/job", "post", "candidateBulk1JobCreate", ["200"]],
  ["/services/async/65.0/job/{jobId}", "get", "candidateBulk1JobGet", ["200"]],
  [
    "/services/async/65.0/job/{jobId}",
    "post",
    "candidateBulk1JobUpdate",
    ["200"],
  ],
  [
    "/services/async/65.0/job/{jobId}",
    "delete",
    "candidateBulk1JobDelete",
    ["204"],
  ],
  [
    "/services/async/65.0/job/{jobId}/batch",
    "get",
    "candidateBulk1BatchList",
    ["200"],
  ],
  [
    "/services/async/65.0/job/{jobId}/batch",
    "post",
    "candidateBulk1BatchCreate",
    ["201", "413"],
  ],
  [
    "/services/async/65.0/job/{jobId}/batch/{batchId}",
    "get",
    "candidateBulk1BatchGet",
    ["200"],
  ],
  [
    "/services/async/65.0/job/{jobId}/batch/{batchId}/request",
    "get",
    "candidateBulk1BatchRequest",
    ["200"],
  ],
  [
    "/services/async/65.0/job/{jobId}/batch/{batchId}/result",
    "get",
    "candidateBulk1BatchResult",
    ["200"],
  ],
  [
    "/services/async/65.0/job/{jobId}/batch/{batchId}/result/{resultId}",
    "get",
    "candidateBulk1BatchResultOne",
    ["200"],
  ],
];
