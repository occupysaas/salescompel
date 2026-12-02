import { ApiError } from '../api.ts';
export function errorCode(e: unknown): string { return e instanceof ApiError ? e.code : e instanceof Error && /^INVALID_/.test(e.message) ? e.message : 'REQUEST_FAILED'; }
