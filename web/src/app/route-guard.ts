import type { NavigationGuard } from 'vue-router';
import type { SessionUser } from '../session.ts';
import { canonicalObject, signedOutRedirect } from './routing.ts';
interface Services {
  bootstrap(): Promise<SessionUser | null>;
  loadObjects(): Promise<{ name: string; queryable: boolean }[]>;
  applyLanguage(user: SessionUser): Promise<void>;
}
export function createSessionGuard(services: Services): { beforeEach: NavigationGuard; reset(): void } {
  let languageUser = '';
  return {
    reset() { languageUser = ''; },
    async beforeEach(to) {
      if (to.path.startsWith('/preview/') || to.path === '/preview' || to.path === '/signed-out' || to.path === '/unavailable') return;
      const unavailable = { path: '/unavailable', query: { return: to.fullPath }, replace: true };
      let user: SessionUser | null;
      try { user = await services.bootstrap(); }
      catch { return unavailable; }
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
            parts[2] = encodeURIComponent(canonical);
            return { path: parts.join('/'), query: to.query, hash: to.hash, replace: true };
          }
        }
      } catch {
        try {
          if (!(await services.bootstrap())) return { path: '/signed-out', query: { return: `#${to.fullPath}`, reason: 'expired' } };
        } catch { return unavailable; }
        return unavailable;
      }
    },
  };
}
export function updatePage(doc: Document = document): void {
  const heading = doc.querySelector<HTMLElement>('main h1');
  if (!heading) return;
  heading.tabIndex = -1;
  heading.focus();
  doc.title = `${heading.textContent?.trim()} | SalesCompel`;
  const announcement = doc.getElementById('route-announcement');
  if (announcement) announcement.textContent = doc.title;
}
