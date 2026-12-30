// Pure rules for route modals: which page (and optionally which detail modal)
// sits under the topmost modal route. See the design spec, "Route modals".
export interface Layers { page: string; detail?: string }
export interface RouteLike {
  path: string;
  fullPath: string;
  params: Record<string, string | string[]>;
  query: Record<string, unknown>;
  meta: { modal?: 'standard' | 'full'; kind?: 'detail' | 'form' };
}
export const isModal = (r: RouteLike): boolean => !!r.meta.modal;
export function nextLayers(to: RouteLike, from: RouteLike, fromLayers: Layers | null): Layers | null {
  if (!isModal(to)) return null;
  if (!isModal(from)) return { page: from.fullPath };
  const base = fromLayers ?? fallbackLayers(from);
  if (to.meta.kind === 'form' && from.meta.kind === 'detail') return { page: base.page, detail: from.fullPath };
  if (to.meta.kind === 'detail' && from.meta.kind === 'form') return { page: base.page };
  return base;
}
export function parentReference(to: RouteLike): { field: string; id: string } | null {
  const parent = to.query.parent;
  if (typeof parent !== 'string') return null;
  const split = parent.indexOf(':');
  if (split < 1 || split === parent.length - 1) return null;
  return { field: parent.slice(0, split), id: parent.slice(split + 1) };
}
const enc = encodeURIComponent;
// The object of a /r/<object>/... or /o/<object>/... route; Lead convert has no :object param.
function objectOf(r: RouteLike): string {
  if (typeof r.params.object === 'string') return r.params.object;
  return decodeURIComponent(r.path.split('/')[2] ?? '');
}
export function fallbackLayers(to: RouteLike, parentObject?: string): Layers {
  if (/^\/flow(?:-run)?\//.test(to.path)) return { page: '/' };
  if (to.path.startsWith('/analytics/dashboards')) return { page: '/analytics/dashboards' };
  if (to.path.startsWith('/analytics/')) return { page: '/analytics/reports' };
  if (to.path.startsWith('/setup/flows/')) return { page: '/setup/flows' };
  if (to.path.startsWith('/setup/flow-failures/')) return { page: '/setup/flow-failures' };
  if (to.path.startsWith('/setup/workflow-rules/')) return { page: '/setup/workflow-rules' + (typeof to.query.object === 'string' ? '?object=' + enc(to.query.object) : '') };
  if (to.path.startsWith('/setup/outbound-messages/')) return { page: '/setup/outbound-messages' };
  if (to.path.startsWith('/setup/assignment-rules/')) return { page: '/setup/assignment-rules' };
  if (to.path.startsWith('/setup/named-credentials/')) return { page: '/setup/named-credentials' };
  if (to.path.startsWith('/setup/external-credentials/')) return { page: '/setup/named-credentials?tab=external' };
  if (to.path.startsWith('/setup/external-services/') || to.path.startsWith('/setup/http-callouts/')) return { page: '/setup/external-services' };
  if (to.path.startsWith('/setup/')) return { page: `/setup/objects/${enc(objectOf(to))}/${to.path.includes('/formula-fields') ? 'formula-fields' : 'validation-rules'}` };
  const object = objectOf(to);
  const list = `/o/${enc(object)}`;
  if (to.path.startsWith('/o/')) {
    const parent = parentReference(to);
    return parent && parentObject ? { page: `/o/${enc(parentObject)}`, detail: `/r/${enc(parentObject)}/${enc(parent.id)}` } : { page: list };
  }
  if (to.meta.kind === 'form') return { page: list, detail: `/r/${enc(object)}/${enc(String(to.params.id))}` };
  return { page: list };
}
export const closeTarget = (top: RouteLike, layers: Layers): string =>
  top.meta.kind === 'form' && layers.detail ? layers.detail : layers.page;
// A navigation that closed a modal to the page, or changed only the page's query (the list view
// editor), leaves focus where the closing modal returned it instead of moving it to the heading.
export const keepsNavigationFocus = (to: RouteLike, from: RouteLike): boolean =>
  (isModal(from) && !isModal(to)) || (!isModal(to) && !isModal(from) && to.path === from.path);
export const shouldNotifyClosed = (to: RouteLike, from: RouteLike): boolean =>
  isModal(from) && (!isModal(to) || from.meta.kind === 'form') &&
  !(from.path.startsWith('/flow/') && to.path.startsWith('/flow-run/'));
const appPath = (value: unknown): value is string => typeof value === 'string' && value.startsWith('/') && !value.startsWith('//');
export function readSavedLayers(state: unknown): Layers | null {
  const saved = (state as { scLayers?: unknown } | null)?.scLayers as { page?: unknown; detail?: unknown } | null | undefined;
  if (!saved || typeof saved !== 'object' || !appPath(saved.page)) return null;
  if (saved.detail === undefined) return { page: saved.page };
  return appPath(saved.detail) ? { page: saved.page, detail: saved.detail } : null;
}
