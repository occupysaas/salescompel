import type { ObjectSummary } from '../api.ts';
export type { ObjectSummary } from '../api.ts';
export interface NavItem {
  key: string;
  label: string;
  path?: string;
  object?: string;
  state: 'live' | 'planned';
  children?: NavItem[];
  literalLabel?: boolean;
}
const destinations: Record<string, string> = {
  leads: 'Lead', contacts: 'Contact', accounts: 'Account',
  opportunities: 'Opportunity', products: 'Product2', priceBooks: 'Pricebook2',
};
const planned = (key: string, children?: NavItem[]): NavItem => ({
  key, label: key === 'accounts' || key === 'contacts' ? `nav.${key}` : `preview.nav.${key}`,
  state: 'planned', ...(destinations[key] ? { object: destinations[key] } : {}),
  ...(children ? { children } : {}),
});
const subitems = (key: string, extras: string[]) => planned(key, extras.map(key => planned(key)));
const contacts = () => subitems('contacts', ['allContacts', 'recentlyViewed', 'myContacts', 'newContacts', 'birthdays']);
const accounts = () => subitems('accounts', ['allAccounts', 'recentlyViewed', 'myAccounts', 'newAccounts']);
export const navigation: NavItem[] = [
  planned('home'),
  planned('sales', [planned('leads'), contacts(), accounts(),
    ...['opportunities', 'products', 'priceBooks', 'calendar', 'analytics', 'invoices', 'videoCalls'].map(key => planned(key))]),
  planned('service', [planned('cases'), contacts(), accounts(),
    ...['quickText', 'messagingSessions', 'analytics', 'knowledge'].map(key => planned(key))]),
  planned('marketing', [planned('home'), planned('campaigns'), contacts(),
    ...['leads', 'actionableLists', 'segments', 'flows', 'content', 'analytics', 'briefs', 'consent', 'listSends'].map(key => planned(key))]),
  planned('products'), planned('automation'),
];
export function liveNavigation(items: NavItem[], sobjects: ObjectSummary[]): NavItem[] {
  const available = sobjects.filter(o => o.queryable);
  const map = (entries: NavItem[]): NavItem[] => entries.map(item => {
    const object = available.find(o => o.name.toLowerCase() === item.object?.toLowerCase());
    return { ...item, state: object ? 'live' : 'planned',
      path: object ? `/o/${encodeURIComponent(object.name)}` : undefined,
      ...(item.children ? { children: map(item.children) } : {}),
    };
  });
  const result = map(items);
  const custom = available.filter(o => o.name.endsWith('__c')).sort((a, b) => a.labelPlural.localeCompare(b.labelPlural));
  if (custom.length) result.splice(2, 0, { key: 'objects', label: 'app.objects', state: 'live', children: custom.map(o => ({
    key: o.name, label: o.labelPlural, literalLabel: true, object: o.name, path: `/o/${encodeURIComponent(o.name)}`, state: 'live',
  })) });
  return result;
}
