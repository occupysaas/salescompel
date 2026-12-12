import { ApiError } from '../api.ts';
import { ThrottledError } from '../session.ts';
const limit = 'REQUEST_LIMIT_EXCEEDED';
/** The code of a refusal for volume, with the seconds to wait when the server throttled; undefined for any other error. */
export function limitCode(e: unknown): string | undefined {
  if (e instanceof ThrottledError || e instanceof ApiError && e.retryAfter !== undefined) return `${limit}:${e.retryAfter}`;
  return e instanceof ApiError && e.code === limit ? limit : undefined;
}
/** The catalog key and values for a code of limitCode; undefined for any other code. */
export function limitMessage(code: string | undefined): { key: string; values: Record<string, number> } | undefined {
  if (code === limit) return { key: 'state.dailyLimit', values: {} };
  const seconds = /^REQUEST_LIMIT_EXCEEDED:([1-9]\d{0,8})$/.exec(code ?? '')?.[1];
  return seconds ? { key: 'state.throttled', values: { seconds: Number(seconds) } } : undefined;
}
export function errorCode(e: unknown): string { return limitCode(e) ?? (e instanceof ApiError ? e.code : e instanceof Error && /^INVALID_/.test(e.message) ? e.message : 'REQUEST_FAILED'); }
