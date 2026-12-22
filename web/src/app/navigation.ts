import type { ObjectSummary } from '../api.ts';
export type { ObjectSummary } from '../api.ts';
export interface NavItem {
  key: string;
  label: string;
  path?: string;
  object?: string;
  state: 'live' | 'planned';
  currentEligible?: boolean;
  children?: NavItem[];
  literalLabel?: boolean;
}
const destinations: Record<string, string> = {
  leads: 'Lead', contacts: 'Contact', accounts: 'Account',
  quotes: 'Quote', campaigns: 'Campaign', opportunities: 'Opportunity', products: 'Product2', priceBooks: 'Pricebook2',
};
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

const planned = (key: string, children?: NavItem[]): NavItem => ({
  key, label: key === 'accounts' || key === 'contacts' ? `nav.${key}` : `preview.nav.${key}`,
  state: key === 'analytics' ? 'live' : 'planned', ...(key === 'analytics' ? { path: '/analytics' } : {}), ...(destinations[key] ? { object: destinations[key] } : {}),
  ...(children ? { children } : {}),
});
const subitems = (key: string, extras: string[]) => planned(key, extras.map(key => planned(key)));
const contacts = () => subitems('contacts', ['allContacts', 'recentlyViewed', 'myContacts', 'newContacts', 'birthdays']);
const accounts = () => subitems('accounts', ['allAccounts', 'recentlyViewed', 'myAccounts', 'newAccounts']);
export const navigation: NavItem[] = [
  planned('home'),
  planned('sales', [planned('leads'), contacts(), accounts(),
    ...['opportunities', 'quotes', 'campaigns', 'products', 'priceBooks', 'calendar', 'analytics', 'invoices', 'videoCalls'].map(key => planned(key))]),
  planned('service', [planned('cases'), contacts(), accounts(),
    ...['quickText', 'messagingSessions', 'analytics', 'knowledge'].map(key => planned(key))]),
  planned('marketing', [planned('home'), planned('campaigns'), contacts(),
    ...['leads', 'actionableLists', 'segments', 'flows', 'content', 'analytics', 'briefs', 'consent', 'listSends'].map(key => planned(key))]),
  planned('products'), planned('automation'),
];
export function liveNavigation(items: NavItem[], sobjects: ObjectSummary[]): NavItem[] {
  const available = sobjects.filter(o => o.queryable);
  const seen = new Set<string>();
  const map = (entries: NavItem[]): NavItem[] => entries.map(item => {
    const object = available.find(o => o.name.toLowerCase() === item.object?.toLowerCase());
    const currentEligible = !!object && !seen.has(object.name);
    if (object) seen.add(object.name);
    if (item.key === 'analytics') {
      const first = !seen.has('/analytics'); seen.add('/analytics');
      return { ...item, state: 'live', path: '/analytics', currentEligible: first };
    }
    return { ...item, currentEligible, state: object ? 'live' : 'planned',
      path: object ? `/o/${encodeURIComponent(object.name)}` : undefined,
      ...(item.children ? { children: map(item.children) } : {}),
    };
  });
  const result = map(items);
  const custom = available.filter(o => o.name.endsWith('__c')).sort((a, b) => a.labelPlural.localeCompare(b.labelPlural));
  if (custom.length) result.splice(2, 0, { key: 'objects', label: 'app.objects', state: 'live', children: custom.map(o => ({
    key: o.name, label: o.labelPlural, literalLabel: true, currentEligible: true, object: o.name, path: `/o/${encodeURIComponent(o.name)}`, state: 'live',
  })) });
  return result;
}

/** The Forecasts entry, shown when the forecast items can be queried (Plan 81). */
export function forecastNavigation(sobjects: ObjectSummary[]): NavItem | null {
  return sobjects.some(o => o.name === 'ForecastingItem' && o.queryable)
    ? { key: 'forecasts', label: 'nav.forecasts', path: '/forecasts', state: 'live', currentEligible: true } : null;
}
/** The Setup entry, shown only when the session may use Setup (see setup/setup-access.ts). */
export function setupNavigation(allowed: boolean): NavItem | null {
  return allowed ? { key: 'setup', label: 'nav.setup', path: '/setup', state: 'live', currentEligible: true } : null;
}
export function isCurrentNavigation(item: NavItem, path: string): boolean {
  return item.currentEligible !== false && (item.path === '/analytics' || item.path === '/forecasts' || item.path === '/setup'
    ? path === item.path || path.startsWith(`${item.path}/`)
    : item.path === path && /^\/o\/[^/]+$/.test(path));
}
