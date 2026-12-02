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
let initialized = false;
let generation = 0;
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
async function refresh(): Promise<SessionUser | null> {
  if (pending) return pending;
  const current = generation;
  const request = (async () => {
    try {
      const response = await post('token');
      if (!response.ok) throw new SessionError();
      const result = await response.json() as { accessToken: string; expiresIn: number; user: SessionUser };
      if (current !== generation) return null;
      if (!result.accessToken || !result.user || !Number.isFinite(result.expiresIn) || result.expiresIn <= 0) throw new SessionError();
      token = result.accessToken;
      user = result.user;
      expiresAt = Date.now() + result.expiresIn * 1000;
      initialized = true;
      clearTimeout(timer);
      timer = setTimeout(() => { void refresh(); }, Math.max(1000, (result.expiresIn - 60) * 1000));
      // Node tests should exit without waiting for a browser session timer.
      (timer as unknown as { unref?: () => void }).unref?.();
      return user;
    } catch {
      if (current === generation) endSession();
      return null;
    }
  })();
  pending = request;
  try { return await request; }
  finally { if (pending === request) pending = undefined; }
}
export async function bootstrap(): Promise<SessionUser | null> {
  if (pending) return pending;
  return initialized ? user : refresh();
}
export function signIn(returnRoute: string): void {
  window.location.assign(`/candidate/session/start?return=${encodeURIComponent(returnRoute)}`);
}
export async function signOut(): Promise<void> {
  endSession('signedOut');
  try {
    const response = await post('logout');
    if (!response.ok) throw new Error('LOGOUT_FAILED');
  } finally {
    // Allow an explicit bootstrap (e.g. a subsequent sign-in) to try again.
    initialized = false;
  }
}
export async function accessToken(): Promise<string> {
  if (token && Date.now() >= expiresAt - 60000) await refresh();
  if (!token) throw new SessionError();
  return token;
}
/** Concurrent 401s for the same token share a single refresh. */
export async function refreshAfterUnauthorized(rejectedToken: string): Promise<string> {
  if (token === rejectedToken && token) await refresh();
  if (!token) throw new SessionError();
  return token;
}
