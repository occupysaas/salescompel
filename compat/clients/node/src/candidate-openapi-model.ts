export interface CandidateExchange {
  method: string;
  path: string;
  request: { contentType: string | null; body?: Uint8Array };
  response: { status: number; contentType: string | null; body: Uint8Array };
}
export type CandidateTrafficIssueCode =
  | "route"
  | "method"
  | "parameters"
  | "request-media"
  | "request-json"
  | "request-schema"
  | "status"
  | "response-media"
  | "response-json"
  | "response-schema"
  | "response-body"
  | "budget";
export interface CandidateTrafficResult {
  operationId?: string;
  requestIssues: CandidateTrafficIssueCode[];
  responseIssues: CandidateTrafficIssueCode[];
}
export interface CandidateTrafficValidator {
  validate(exchange: CandidateExchange): CandidateTrafficResult;
}

export const requestMedia = [
  "application/json",
  "application/x-www-form-urlencoded",
  "multipart/form-data",
  "text/xml",
];
export const responseMedia = [
  "application/json",
  "application/yaml",
  "text/html",
  "text/xml",
];
// Text media whose schema must be a plain string.
export const stringMedia = ["text/html", "text/xml", "multipart/form-data"];

// Only the deploy upload carries an opaque zip part that is not validated.
export const opaqueUpload = (media: string, operationId?: string) =>
  media === "multipart/form-data" &&
  operationId === "candidateDeployRequestCreate";
