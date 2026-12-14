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
  "text/csv",
  "text/xml",
];
export const responseMedia = [
  "application/json",
  "application/octetstream",
  "application/yaml",
  "text/csv",
  "text/html",
  "text/xml",
];
// Text media whose schema must be a plain string.
export const stringMedia = [
  "application/octetstream",
  "text/csv",
  "text/html",
  "text/xml",
  "multipart/form-data",
];

// Opaque uploads are not validated: the deploy zip part, the Bulk multipart
// create (job and content parts).
export const opaqueUpload = (media: string, operationId?: string) =>
  media === "multipart/form-data" &&
  (operationId === "candidateDeployRequestCreate" ||
    operationId === "candidateBulkIngestCreate");

const mediaToken = "[!#$%&'*+.^_`|~0-9A-Za-z-]+";
const mediaQuoted =
  '"(?:[\\t\\x20\\x21\\x23-\\x5b\\x5d-\\x7e\\x80-\\xff]|\\\\[\\t\\x20-\\x7e\\x80-\\xff])*"';
const mediaSyntax = new RegExp(
  "^[ \\t]*(" +
    mediaToken +
    "/" +
    mediaToken +
    ")[ \\t]*(?:;[ \\t]*" +
    mediaToken +
    "=(?:" +
    mediaToken +
    "|" +
    mediaQuoted +
    ")[ \\t]*)*(?![\\s\\S])",
);
export const mediaType = (value: string | null): string | undefined =>
  value === null ? undefined : mediaSyntax.exec(value)?.[1].toLowerCase();

// Response headers a contract may declare; they are documented, not validated.
export const responseHeaders = [
  "Allow",
  "ETag",
  "Last-Modified",
  "Retry-After",
  "Sforce-Limit-Info",
  "Sforce-Locator",
  "Sforce-NumberOfRecords",
];
