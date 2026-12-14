import type { NavigationGuard } from 'vue-router';
import type { SessionUser } from '../session.ts';
import { limitCode } from '../records/errors.ts';
import { canonicalObject, signedOutRedirect, sessionEndedRedirect } from './routing.ts';
interface Services {
  bootstrap(): Promise<SessionUser | null>;
  loadObjects(): Promise<{ name: string; queryable: boolean }[]>;
  applyLanguage(user: SessionUser): Promise<void>;
}
export function createSessionGuard(services: Services): { beforeEach: NavigationGuard; reset(): void; sessionEndedRedirect: typeof sessionEndedRedirect } {
  let languageUser = '';
  let pending = 0;
  return {
    sessionEndedRedirect(current, reason, logoutError) {
      return pending ? null : sessionEndedRedirect(current, reason, logoutError);
    },
    reset() { languageUser = ''; },
    async beforeEach(to) {
      if (to.path === '/signed-out' || to.path === '/unavailable') return;
      pending++;
      try {
        const unavailable = (error: unknown) => {
          const limit = limitCode(error);
          return { path: '/unavailable', query: { return: to.fullPath, ...(limit ? { limit } : {}) }, replace: true };
        };
        let user: SessionUser | null;
        try { user = await services.bootstrap(); }
        catch (error) { return unavailable(error); }
        if (!user) return signedOutRedirect(to.fullPath);
        const identity = `${user.id}:${user.language}`;
        if (identity !== languageUser) {
          await services.applyLanguage(user);
          languageUser = identity;
        }
        if (to.name === 'not-found' || to.path === '/unavailable') return;
        try {
          const objects = await services.loadObjects();
          if (typeof to.params.object === 'string') {
            const canonical = canonicalObject(to.params.object, objects);
            if (!canonical) return { name: 'not-found', params: { pathMatch: to.path.slice(1).split('/') }, replace: true };
            if (canonical !== to.params.object) {
              const parts = to.path.split('/');
              // /o/<object>, /r/<object>, and /setup/objects/<object>/...
              parts[parts[1] === 'setup' ? 3 : 2] = encodeURIComponent(canonical);
              return { path: parts.join('/'), query: to.query, hash: to.hash, replace: true };
            }
          }
        } catch (error) {
          try {
            if (!(await services.bootstrap())) return { path: '/signed-out', query: { return: `#${to.fullPath}`, reason: 'expired' } };
          } catch (later) { return unavailable(later); }
          return unavailable(error);
        }
      } finally { pending--; }
    },
  };
}
// keepFocus: the navigation closed a modal or changed only the query (see keepsNavigationFocus);
// focus then stays on a connected element inside main, such as the closed modal's opener.
export function updatePage(doc: Document = document, keepFocus = false): void {
  // With a modal open, its title names the page; focus follows the modal's own rules.
  const modalTitle = Array.from(doc.querySelectorAll('dialog[open]')).at(-1)?.querySelector('[data-modal-title]');
  if (modalTitle) {
    announce(doc, modalTitle.textContent);
    return;
  }
  const heading = doc.querySelector<HTMLElement>('main h1');
  if (!heading) return;
  const active = doc.activeElement;
  if (keepFocus && active && active !== doc.body && active.isConnected && doc.querySelector('main')?.contains(active)) {
    announce(doc, heading.textContent);
    return;
  }
  heading.tabIndex = -1;
  heading.focus();
  announce(doc, heading.textContent);
}
function announce(doc: Document, title: string | null): void {
  doc.title = `${title?.trim()} | SalesCompel`;
  const announcement = doc.getElementById('route-announcement');
  if (announcement) announcement.textContent = doc.title;
}
