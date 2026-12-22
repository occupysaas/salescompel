// Client for Setup → Territories (Plan 82). The territory objects are read with SOQL and written through the
// record API; candidate/territories/runRules runs the active model's assignment rules. Writes need Manage Users
// or Modify All Data.
import { queryLocator } from '../records/query-locator.ts';
import { api } from '../api.ts';

export type Request = (path: string, method?: string, data?: unknown) => Promise<unknown>;
export interface TerritoryModel {
  id: string; name: string; developerName: string;
  /** Planning, Active or Archived. */
  state: string;
  activatedDate: string | null;
  /** When the assignment rules last ran over every account. */
  lastRunRulesEndDate: string | null;
}
export interface Territory {
  id: string; name: string; developerName: string; modelId: string; parentId: string | null;
  /** The territory type's label. */
  type: string;
  accountAccess: string; opportunityAccess: string; caseAccess: string; contactAccess: string;
}
export interface TerritoryUser { id: string; userId: string; name: string; username: string; role: string }
/** byRule is true when an assignment rule placed the account; such a row comes back when the rules run. */
export interface TerritoryAccount { id: string; accountId: string; name: string; byRule: boolean }
export interface TerritoryDetail {
  territory: Territory; modelName: string; modelState: string;
  users: TerritoryUser[]; accounts: TerritoryAccount[];
  /** More users or accounts exist than the page shows. */
  moreUsers: boolean; moreAccounts: boolean;
}
/** Thrown when the name typed for a user or an account names none, or (accounts) more than one. */
export class TerritoryLookupError extends Error {
  kind: 'none' | 'several';
  constructor(kind: 'none' | 'several') { super(kind); this.kind = kind; }
}

/** How many users and accounts a territory's page lists. */
export const territoryPage = 200;
type Row = Record<string, any>;
const enc = encodeURIComponent;
/** A SOQL string literal. */
export const quote = (value: string) => `'${value.replace(/\\/g, '\\\\').replace(/'/g, "\\'")}'`;
const territoryFields = 'Id, Name, DeveloperName, Territory2ModelId, ParentTerritory2Id, Territory2Type.MasterLabel, AccountAccessLevel, OpportunityAccessLevel, CaseAccessLevel, ContactAccessLevel';
const territory = (r: Row): Territory => ({
  id: r.Id, name: r.Name ?? '', developerName: r.DeveloperName ?? '', modelId: r.Territory2ModelId, parentId: r.ParentTerritory2Id ?? null,
  type: r.Territory2Type?.MasterLabel ?? '', accountAccess: r.AccountAccessLevel ?? '', opportunityAccess: r.OpportunityAccessLevel ?? '',
  caseAccess: r.CaseAccessLevel ?? '', contactAccess: r.ContactAccessLevel ?? '',
});
const byName = <T extends { name: string }>(rows: T[]) => rows.sort((a, b) => a.name.localeCompare(b.name));

export const territoriesApi = (request: Request = api) => {
  const query = async (soql: string): Promise<Row[]> => {
    const out: Row[] = [];
    for (let path = `query?q=${enc(soql)}`; path;) {
      const page = (await request(path)) as { records?: Row[]; nextRecordsUrl?: string };
      out.push(...page.records ?? []);
      path = page.nextRecordsUrl ? queryLocator(page.nextRecordsUrl) : '';
    }
    return out;
  };
  return {
    models: async (): Promise<TerritoryModel[]> => byName((await query('SELECT Id, Name, DeveloperName, State, ActivatedDate, LastRunRulesEndDate FROM Territory2Model')).map(r => ({
      id: r.Id, name: r.Name ?? '', developerName: r.DeveloperName ?? '', state: r.State ?? '', activatedDate: r.ActivatedDate ?? null, lastRunRulesEndDate: r.LastRunRulesEndDate ?? null,
    }))),
    territories: async (modelId: string): Promise<Territory[]> =>
      byName((await query(`SELECT ${territoryFields} FROM Territory2 WHERE Territory2ModelId = ${quote(modelId)}`)).map(territory)),
    detail: async (id: string): Promise<TerritoryDetail | null> => {
      const [found] = await query(`SELECT ${territoryFields}, Territory2Model.Name, Territory2Model.State FROM Territory2 WHERE Id = ${quote(id)}`);
      if (!found) return null;
      const [users, accounts] = await Promise.all([
        query(`SELECT Id, UserId, User.Name, User.Username, RoleInTerritory2 FROM UserTerritory2Association WHERE Territory2Id = ${quote(id)} LIMIT ${territoryPage + 1}`),
        query(`SELECT Id, ObjectId, Object.Name, AssociationCause FROM ObjectTerritory2Association WHERE Territory2Id = ${quote(id)} LIMIT ${territoryPage + 1}`),
      ]);
      return {
        territory: territory(found), modelName: found.Territory2Model?.Name ?? '', modelState: found.Territory2Model?.State ?? '',
        moreUsers: users.length > territoryPage, moreAccounts: accounts.length > territoryPage,
        users: byName(users.slice(0, territoryPage).map(r => ({ id: r.Id, userId: r.UserId, name: r.User?.Name ?? '', username: r.User?.Username ?? '', role: r.RoleInTerritory2 ?? '' }))),
        accounts: byName(accounts.slice(0, territoryPage).map(r => ({ id: r.Id, accountId: r.ObjectId, name: r.Object?.Name ?? '', byRule: r.AssociationCause === 'Territory2AssignmentRule' }))),
      };
    },
    setState: (modelId: string, state: 'Active' | 'Archived') => request(`sobjects/Territory2Model/${enc(modelId)}`, 'PATCH', { State: state }),
    runRules: () => request('candidate/territories/runRules', 'POST') as Promise<{ accounts: number }>,
    /** Assigns the user with this username; role may be empty. */
    addUser: async (territoryId: string, username: string, role: string) => {
      const [user] = await query(`SELECT Id FROM User WHERE Username = ${quote(username)}`);
      if (!user) throw new TerritoryLookupError('none');
      return request('sobjects/UserTerritory2Association', 'POST', { UserId: user.Id, Territory2Id: territoryId, ...(role ? { RoleInTerritory2: role } : {}) });
    },
    removeUser: (id: string) => request(`sobjects/UserTerritory2Association/${enc(id)}`, 'DELETE'),
    /** Assigns the one account with exactly this name by hand. */
    addAccount: async (territoryId: string, name: string) => {
      const found = await query(`SELECT Id FROM Account WHERE Name = ${quote(name)} LIMIT 2`);
      if (found.length !== 1) throw new TerritoryLookupError(found.length ? 'several' : 'none');
      return request('sobjects/ObjectTerritory2Association', 'POST', { ObjectId: found[0].Id, Territory2Id: territoryId, AssociationCause: 'Territory2Manual' });
    },
    removeAccount: (id: string) => request(`sobjects/ObjectTerritory2Association/${enc(id)}`, 'DELETE'),
  };
};
export type TerritoriesApi = ReturnType<typeof territoriesApi>;
