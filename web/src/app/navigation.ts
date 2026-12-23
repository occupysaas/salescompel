import type { ObjectSummary } from '../api.ts';
export type { ObjectSummary } from '../api.ts';
export interface NavItem {
  key: string;
  label: string;
  path?: string;
  object?: string;
  currentEligible?: boolean;
  children?: NavItem[];
  literalLabel?: boolean;
}
// One-release redirects for bookmarks into the retired fixture preview.
const previewDestinations: Record<string, string> = { accounts: 'Account', contacts: 'Contact' };
export function previewDestination(path: string): string {
  const [, , object, id, action] = path.split('/');
  const name = previewDestinations[object ?? ''];
  if (!name) return '/';
  if (!id) return `/o/${name}`;
  if (id === 'new') return `/o/${name}/new`;
  return `/r/${name}/${id}${action === 'edit' ? '/edit' : ''}`;
}

const list = (key: string, object: string, label = `preview.nav.${key}`): NavItem => ({ key, label, object, path: `/o/${object}` });
const leads = list('leads', 'Lead'), campaigns = list('campaigns', 'Campaign'), products = list('products', 'Product2');
const contacts = list('contacts', 'Contact', 'nav.contacts'), accounts = list('accounts', 'Account', 'nav.accounts');
const analytics: NavItem = { key: 'analytics', label: 'preview.nav.analytics', path: '/analytics' };
/** Setup pages with an entry of their own, which is current there in place of Setup. */
const automation: NavItem[] = [
  { key: 'flows', label: 'setup.flows.title', path: '/setup/flows' },
  { key: 'workflowRules', label: 'setup.workflow.title', path: '/setup/workflow-rules' },
  { key: 'assignmentRules', label: 'setup.assignmentRules.title', path: '/setup/assignment-rules' },
];
/** The sidebar holds only pages that exist; what is planned is on the roadmap. */
export const navigation: NavItem[] = [
  { key: 'home', label: 'preview.nav.home', path: '/' },
  { key: 'sales', label: 'preview.nav.sales', children: [leads, contacts, accounts, list('opportunities', 'Opportunity'), list('quotes', 'Quote'),
    campaigns, products, list('priceBooks', 'Pricebook2'), analytics] },
  { key: 'marketing', label: 'preview.nav.marketing', children: [campaigns, contacts, leads,
    { key: 'listEmails', label: 'listEmail.historyTitle', path: '/list-emails' }, analytics] },
  products,
  { key: 'automation', label: 'preview.nav.automation', children: automation },
];
/** The entries this session can open: queryable objects, and Automation with access to Setup. */
export function liveNavigation(items: NavItem[], sobjects: ObjectSummary[], setup: boolean): NavItem[] {
  const available = sobjects.filter(o => o.queryable);
  const seen = new Set<string>();
  const map = (entries: NavItem[]): NavItem[] => entries.flatMap((item): NavItem[] => {
    if (item.key === 'automation' && !setup) return [];
    if (item.children) {
      const children = map(item.children);
      return children.length ? [{ ...item, children }] : [];
    }
    if (item.object && !available.some(o => o.name === item.object)) return [];
    const currentEligible = !seen.has(item.path!);
    seen.add(item.path!);
    return [{ ...item, currentEligible }];
  });
  const result = map(items);
  const custom = available.filter(o => o.name.endsWith('__c')).sort((a, b) => a.labelPlural.localeCompare(b.labelPlural));
  if (custom.length) result.splice(result.findIndex(i => i.key === 'sales') + 1, 0, { key: 'objects', label: 'app.objects', children: custom.map(o => ({
    key: o.name, label: o.labelPlural, literalLabel: true, currentEligible: true, object: o.name, path: `/o/${encodeURIComponent(o.name)}`,
  })) });
  return result;
}

/** The Forecasts entry, shown when the forecast items can be queried (Plan 81). */
export function forecastNavigation(sobjects: ObjectSummary[]): NavItem | null {
  return sobjects.some(o => o.name === 'ForecastingItem' && o.queryable)
    ? { key: 'forecasts', label: 'nav.forecasts', path: '/forecasts', currentEligible: true } : null;
}
/** The Setup entry, shown only when the session may use Setup (see setup/setup-access.ts). */
export function setupNavigation(allowed: boolean): NavItem | null {
  return allowed ? { key: 'setup', label: 'nav.setup', path: '/setup', currentEligible: true } : null;
}
export function isCurrentNavigation(item: NavItem, path: string): boolean {
  if (!item.path || item.currentEligible === false) return false;
  if (path === item.path) return true;
  // A list's records and forms open over it; the other pages have pages below them.
  if (item.path === '/' || item.path.startsWith('/o/') || !path.startsWith(`${item.path}/`)) return false;
  return item.path !== '/setup' || !automation.some(i => isCurrentNavigation(i, path));
}
