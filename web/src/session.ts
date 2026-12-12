export interface SessionUser {
  id: string;
  name: string;
  username: string;
  language: string;
  locale: string;
  timeZone: string;
}
type EndReason = 'expired' | 'signedOut';
let token = '';
let expiresAt = 0;
let user: SessionUser | null = null;
export function sessionDateFormat(locale: string | undefined, options: Intl.DateTimeFormatOptions = {}) {
  try {
    return new Intl.DateTimeFormat(locale, { timeZone: user?.timeZone || undefined, ...options });
  } catch (error) {
    if (!(error instanceof RangeError)) throw error;
    return new Intl.DateTimeFormat(locale, options);
  }
}
let initialized = false;
let generation = 0;
let signingOut = 0;
let retryAt = 0;
let failures = 0;
let refreshError: unknown;
let pending: Promise<SessionUser | null> | undefined;
let timer: ReturnType<typeof setTimeout> | undefined;
const listeners = new Set<(reason: EndReason) => void>();
export class SessionError extends Error {
  constructor() { super('SESSION_EXPIRED'); }
}
export function onSessionEnded(cb: (reason: EndReason) => void): () => void {
  listeners.add(cb);
  return () => { listeners.delete(cb); };
}
export function endSession(reason: EndReason = 'expired'): void {
  generation++;
  clearTimeout(timer);
  retryAt = 0;
  failures = 0;
  refreshError = undefined;
  token = '';
  expiresAt = 0;
  user = null;
  pending = undefined;
  initialized = true;
  for (const cb of listeners) cb(reason);
}
function post(endpoint: string): Promise<Response> {
  return fetch(`/candidate/session/${endpoint}`, {
    method: 'POST', credentials: 'same-origin',
    headers: { 'X-SalesCompel-Session': '1' },
  });
}
function schedule(delay: number): void {
  clearTimeout(timer);
  timer = setTimeout(() => { void refresh(); }, delay);
  (timer as unknown as { unref?: () => void }).unref?.();
}
async function refresh(): Promise<SessionUser | null> {
  if (signingOut) return null;
  if (pending) return pending;
  const current = generation;
  const request = (async () => {
    try {
      const response = await post('token');
      if (response.status === 401) {
        if (current === generation) endSession();
        return null;
      }
      if (!response.ok) throw new Error(`SESSION_REFRESH_${response.status}`);
      const result = await response.json() as { accessToken: string; expiresIn: number; user: SessionUser };
      if (current !== generation) return null;
      if (!result.accessToken || !result.user || !Number.isFinite(result.expiresIn) || result.expiresIn <= 0) throw new Error('INVALID_SESSION_RESPONSE');
      token = result.accessToken;
      user = result.user;
      expiresAt = Date.now() + result.expiresIn * 1000;
      initialized = true;
      retryAt = 0;
      failures = 0;
      refreshError = undefined;
      schedule(Math.max(1000, (result.expiresIn - 60) * 1000));
      return user;
    } catch (error) {
      if (current !== generation) return null;
      refreshError = error;
      // First-load recovery belongs to the visible Retry action, not a hidden timer.
      if (!initialized && !token) throw error;
      const delay = [5000, 15000, 60000][Math.min(failures++, 2)]!;
      retryAt = Date.now() + delay;
      schedule(delay);
      return user;
    }
  })();
  pending = request;
  try { return await request; }
  finally { if (pending === request) pending = undefined; }
}
export async function bootstrap(): Promise<SessionUser | null> {
  if (signingOut) return null;
  if (pending) return pending;
  return initialized ? user : refresh();
}
export function signIn(returnRoute: string): void {
  window.location.assign(`/candidate/session/start?return=${encodeURIComponent(returnRoute)}`);
}
export async function signOut(): Promise<void> {
  signingOut++;
  endSession('signedOut');
  try {
    const response = await post('logout');
    if (!response.ok) throw new Error('LOGOUT_FAILED');
  } finally {
    // Allow an explicit bootstrap (e.g. a subsequent sign-in) to try again.
    signingOut--;
    if (!signingOut) initialized = false;
  }
}
export async function accessToken(): Promise<string> {
  if (signingOut) throw new SessionError();
  if (token && Date.now() >= expiresAt - 60000 && Date.now() >= retryAt) await refresh();
  if (!token || Date.now() >= expiresAt) throw refreshError ?? new SessionError();
  return token;
}
/** Concurrent 401s for the same token share a single refresh. */
export async function refreshAfterUnauthorized(rejectedToken: string): Promise<string> {
  if (signingOut) throw new SessionError();
  if (token === rejectedToken && token) {
    if (Date.now() >= retryAt) await refresh();
    if (refreshError) throw refreshError;
  }
  if (!token || Date.now() >= expiresAt) throw refreshError ?? new SessionError();
  return token;
}
