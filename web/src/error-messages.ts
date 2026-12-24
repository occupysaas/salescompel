// Plan 59: the error codes the app can show, each with a sentence in the
// message catalogs under "error.<CODE>". The API's own messages stay in
// English (they follow Salesforce's), so banners and field errors show the
// catalog sentence for the code instead.
export const errorCodes = [
  // Raised by the app itself.
  'REQUEST_FAILED', 'SESSION_EXPIRED', 'INVALID_QUERY', 'INVALID_LOCATOR', 'INVALID_SORT', 'INVALID_ID', 'INVALID_SESSION_RESPONSE',
  'ENTITY_IS_LOCKED', 'ALREADY_IN_PROCESS', 'NO_APPLICABLE_PROCESS', 'APPROVER_NO_ACCESS', 'SUBMITTER_AS_APPROVER', 'CHOOSE_APPROVER', 'APPROVAL_COMMENT_TOO_LONG',
  // Access.
  'NO_MASS_MAIL_PERMISSION', 'MASS_MAIL_LIMIT_EXCEEDED',
  'INSUFFICIENT_ACCESS_OR_READONLY', 'INSUFFICIENT_ACCESS', 'INSUFFICIENT_ACCESS_ON_CROSS_REFERENCE_ENTITY', 'INVALID_SESSION_ID', 'API_CURRENTLY_DISABLED',
  // Missing or deleted things.
  'NOT_FOUND', 'ENTITY_IS_DELETED', 'INVALID_TYPE', 'INVALID_FIELD', 'INVALID_CROSS_REFERENCE_KEY', 'INVALID_QUERY_LOCATOR',
  // Values a save refuses.
  'REQUIRED_FIELD_MISSING', 'FIELD_INTEGRITY_EXCEPTION', 'STRING_TOO_LONG', 'NUMBER_OUTSIDE_VALID_RANGE', 'INVALID_EMAIL_ADDRESS', 'INVALID_DATE_FORMAT',
  'INVALID_OR_NULL_FOR_RESTRICTED_PICKLIST', 'INVALID_ID_FIELD', 'MALFORMED_ID', 'INVALID_INPUT', 'INVALID_FIELD_FOR_INSERT_UPDATE', 'FIELD_NOT_UPDATABLE',
  'DUPLICATE_VALUE', 'INVALID_STATUS', 'INACTIVE_OWNER_OR_USER', 'CIRCULAR_DEPENDENCY', 'JSON_PARSER_ERROR',
  // Rules of particular records.
  'CANNOT_UPDATE_CONVERTED_LEAD', 'CANNOT_INSERT_UPDATE_ACTIVATE_ENTITY', 'STANDARD_PRICE_NOT_DEFINED', 'INVALID_OPERATION', 'DELETE_FAILED', 'UNDELETE_FAILED',
  'ENTITY_FAILED_IFLASTMODIFIED_ON_UPDATE', 'ALL_OR_NONE_OPERATION_ROLLED_BACK', 'PROCESSING_HALTED', 'UNABLE_TO_LOCK_ROW',
  // Queries and search.
  'MALFORMED_QUERY', 'MALFORMED_SEARCH', 'INVALID_SEARCH', 'INVALID_QUERY_FILTER_OPERATOR', 'QUERY_TOO_COMPLICATED',
  'INVALID_QUERY_PARAMETER', 'MATCH_PRECONDITION_FAILED', 'INVALID_ARGUMENT_TYPE', 'REQUEST_RUNNING_TOO_LONG', 'EMAIL_NOT_PROCESSED_DUE_TO_PRIOR_ERROR',
  'MISSING_ARGUMENT', 'UNSUPPORTED_MEDIA_TYPE', 'CONFLICT', 'MISSING_RECORD', 'UNSUPPORTED_API_VERSION',
  // Limits and the server.
  'LIMIT_EXCEEDED', 'REQUEST_ENTITY_TOO_LARGE', 'SERVER_UNAVAILABLE',
] as const;

const known = new Set<string>(errorCodes);

/** Whether the catalogs have a sentence for this code. */
export function knownError(code: string): boolean { return known.has(code); }

/** Whether a value is an error code, as opposed to a sentence the server sent. */
export function isErrorCode(value: string): boolean { return /^[A-Z][A-Z0-9]*(_[A-Z0-9]+)*$/.test(value); }

/** The catalog key for a code. An unknown code gets the generic message, never a blank banner. */
export function errorKey(code: string): string { return known.has(code) ? `error.${code}` : 'error.unknown'; }

/** The code shown after the generic sentence (D59-03): an error code the catalogs don't know, else nothing. */
export function unknownCode(value: string | undefined): string | undefined {
  return value && isErrorCode(value) && !knownError(value) ? value : undefined;
}
