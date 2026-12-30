import type { ObjectSummary } from '../api.ts';
export type { ObjectSummary } from '../api.ts';
export interface NavItem {
  key: string;
  label: string;
  path?: string;
  object?: string;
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
const leads = list('leads', 'Lead'), campaigns = list('campaigns', 'Campaign'), products = list('products', 'Product2'), priceBooks = list('priceBooks', 'Pricebook2');
const contacts = list('contacts', 'Contact', 'nav.contacts'), accounts = list('accounts', 'Account', 'nav.accounts');
const analytics: NavItem[] = [
  { key: 'reports', label: 'analytics.reports', path: '/analytics/reports' },
  { key: 'dashboards', label: 'analytics.dashboards', path: '/analytics/dashboards' },
];
/** Each menu starts with its area's home page. */
const home = (area: string): NavItem => ({ key: `${area}Home`, label: `nav.${area}Home`, path: `/${area}` });
/** Setup pages with an entry of their own, which is current there in place of Setup. */
const automation: NavItem[] = [
  { key: 'flows', label: 'setup.flows.title', path: '/setup/flows' },
  { key: 'workflowRules', label: 'setup.workflow.title', path: '/setup/workflow-rules' },
  { key: 'outboundMessages', label: 'setup.outbound.title', path: '/setup/outbound-messages' },
  { key: 'assignmentRules', label: 'setup.assignmentRules.title', path: '/setup/assignment-rules' },
];
/** Entries that need access to Setup (see setup/setup-access.ts). */
const needsSetup = new Set(['automation', 'setup']);
/**
 * The sidebar's areas, one tile each: Home is a page, the others hold a menu. A menu's entries are pages or labeled
 * groups of pages. It holds only pages that exist; what is planned is on the roadmap.
 */
export const navigation: NavItem[] = [
  { key: 'home', label: 'preview.nav.home', path: '/' },
  { key: 'sales', label: 'preview.nav.sales', children: [home('sales'), leads, contacts, accounts, list('opportunities', 'Opportunity'), list('quotes', 'Quote'),
    campaigns, products, priceBooks, { key: 'forecasts', label: 'nav.forecasts', object: 'ForecastingItem', path: '/forecasts' }, ...analytics] },
  // Until Cases exist (roadmap item 14), Service offers the people it is for.
  { key: 'service', label: 'nav.service', children: [home('service'), contacts, accounts] },
  { key: 'marketing', label: 'preview.nav.marketing', children: [home('marketing'), campaigns, contacts, leads,
    { key: 'listEmails', label: 'listEmail.historyTitle', path: '/list-emails' }, ...analytics] },
  { key: 'settings', label: 'nav.settings', children: [
    home('settings'),
    { key: 'commerce', label: 'nav.commerce', children: [products, priceBooks] },
    { key: 'automation', label: 'preview.nav.automation', children: automation },
    { key: 'setup', label: 'nav.setup', path: '/setup' },
    { key: 'recycleBin', label: 'nav.recycleBin', path: '/recycle-bin' },
  ] },
];
/** The areas with the entries this session can open. Every tile stays, also with an empty menu; custom objects close the Sales menu. */
export function liveNavigation(items: NavItem[], sobjects: ObjectSummary[], setup: boolean): NavItem[] {
  const available = sobjects.filter(o => o.queryable);
  const live = (entries: NavItem[]): NavItem[] => entries.flatMap((item): NavItem[] => {
    if (needsSetup.has(item.key) && !setup) return [];
    if (item.children) {
      const children = live(item.children);
      return children.length ? [{ ...item, children }] : [];
    }
    return item.object && !available.some(o => o.name === item.object) ? [] : [item];
  });
  const custom = available.filter(o => o.name.endsWith('__c')).sort((a, b) => a.labelPlural.localeCompare(b.labelPlural));
  const objects: NavItem = { key: 'objects', label: 'app.objects', children: custom.map(o => ({
    key: o.name, label: o.labelPlural, literalLabel: true, object: o.name, path: `/o/${encodeURIComponent(o.name)}`,
  })) };
  return items.map(area => area.children
    ? { ...area, children: [...live(area.children), ...(area.key === 'sales' && custom.length ? [objects] : [])] } : area);
}

export function isCurrentNavigation(item: NavItem, path: string): boolean {
  if (!item.path) return false;
  if (path === item.path) return true;
  // A list's records and forms open over it; the other pages have pages below them.
  if (item.path === '/' || item.path.startsWith('/o/') || !path.startsWith(`${item.path}/`)) return false;
  return item.path !== '/setup' || !automation.some(i => isCurrentNavigation(i, path));
}
function containsCurrent(item: NavItem, path: string): boolean {
  return isCurrentNavigation(item, path) || (item.children ?? []).some(child => containsCurrent(child, path));
}
/** The area to select on a page: the one in use if it has the page, else the first that has it. A page in no menu keeps the area, but not Home. */
export function areaFor(areas: NavItem[], used: string, path: string): string {
  const area = areas.find(a => a.key === used);
  if (area && containsCurrent(area, path)) return used;
  return areas.find(a => containsCurrent(a, path))?.key ?? (area?.children ? used : '');
}
