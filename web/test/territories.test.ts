import test from 'node:test';
import assert from 'node:assert/strict';
import { ApiError } from '../src/api.ts';
import { TerritoryDetailState, TerritoryListState, territoryTree } from '../src/setup/territory-state.ts';
import {
  quote, territoriesApi, TerritoryLookupError, type TerritoriesApi, type Territory, type TerritoryDetail, type TerritoryModel,
} from '../src/setup/territories-api.ts';

// A stand-in that returns the key, with its values when it has any.
const t = (key: string, values?: Record<string, string | number>) => values ? `${key} ${JSON.stringify(values)}` : key;
const model = (id: string, name: string, state: string): TerritoryModel => ({ id, name, developerName: name, state, activatedDate: null, lastRunRulesEndDate: null });
const territory = (id: string, name: string, parentId: string | null = null): Territory => ({
  id, name, developerName: name, modelId: 'm1', parentId, type: 'Geo', accountAccess: 'Read', opportunityAccess: 'None', caseAccess: 'None', contactAccess: 'None',
});
const detail = (state = 'Active'): TerritoryDetail => ({
  territory: territory('t1', 'West'), modelName: 'FY27', modelState: state, moreUsers: false, moreAccounts: false,
  users: [{ id: 'u1', userId: '005', name: 'Ada', username: 'ada@example.invalid', role: 'Owner' }],
  accounts: [{ id: 'a1', accountId: '001', name: 'Acme', byRule: true }],
});
const fakeApi = (over: Partial<TerritoriesApi>): TerritoriesApi => ({
  models: async () => [], territories: async () => [], detail: async () => detail(), setState: async () => undefined,
  runRules: async () => ({ accounts: 0 }), addUser: async () => undefined, removeUser: async () => undefined,
  addAccount: async () => undefined, removeAccount: async () => undefined, ...over,
});

test('the hierarchy lists parents before children, siblings by name, and keeps orphans and cycles', () => {
  const rows = territoryTree([
    territory('c', 'California', 'w'), territory('w', 'West'), territory('e', 'East'), territory('n', 'Nevada', 'w'), territory('s', 'San Diego', 'c'),
    territory('o', 'Orphan', 'gone'), territory('x', 'Loop A', 'y'), territory('y', 'Loop B', 'x'),
  ]);
  assert.deepEqual(rows.map(r => `${r.depth}:${r.territory.name}`),
    ['0:East', '0:Orphan', '0:West', '1:California', '2:San Diego', '1:Nevada', '0:Loop A', '1:Loop B']);
});

test('the list shows the active model first and keeps the chosen one after an action', async () => {
  const asked: string[] = [];
  const models = [model('m1', 'FY26', 'Archived'), model('m2', 'FY27', 'Active'), model('m3', 'FY28', 'Planning')];
  const api = fakeApi({
    models: async () => models,
    territories: async id => { asked.push(id); return [territory('w', 'West')]; },
    setState: async (id, state) => { asked.push(`${id}=${state}`); },
    runRules: async () => ({ accounts: 7 }),
  });
  const state = new TerritoryListState(t, api);
  await state.load();
  assert.equal(state.modelId, 'm2');
  assert.equal(state.rows.length, 1);
  await state.select('m3');
  assert.equal(state.model?.name, 'FY28');
  assert.equal(await state.activate(models[2]!), true);
  assert.equal(state.modelId, 'm3', 'the model on screen stays chosen');
  assert.equal(state.notice, 'setup.territories.activated {"name":"FY28"}');
  assert.equal(await state.runRules(), true);
  assert.equal(state.notice, 'setup.territories.rulesRan {"count":7}');
  assert.deepEqual(asked, ['m2', 'm3', 'm3=Active', 'm3', 'm3']);
});

test('a failed action keeps the list and shows why; a 403 names the permission', async () => {
  const state = new TerritoryListState(t, fakeApi({
    models: async () => [model('m1', 'FY27', 'Planning')],
    setState: async () => { throw new ApiError(403, 'INSUFFICIENT_ACCESS_OR_READONLY'); },
  }));
  await state.load();
  assert.equal(await state.activate(state.models[0]!), false);
  assert.equal(state.actionError, 'setup.territories.noAccess');
  assert.equal(state.models.length, 1);
  assert.equal(state.busy, false);
  const failed = new TerritoryListState(t, fakeApi({ models: async () => { throw new ApiError(503, 'SERVER_UNAVAILABLE'); } }));
  await failed.load();
  assert.notEqual(failed.error, '');
  assert.equal(failed.loading, false);
});

test('assigning a user or an account explains a name that matches nothing, several or a repeat', async () => {
  const calls: string[] = [];
  const state = new TerritoryDetailState(t, fakeApi({
    addUser: async (id, username, role) => {
      calls.push(`user ${id} ${username} ${role}`);
      if (username === 'nobody') throw new TerritoryLookupError('none');
      if (username === 'twice') throw new ApiError(400, 'DUPLICATE_VALUE');
    },
    addAccount: async (_id, name) => { if (name === 'Acme') throw new TerritoryLookupError('several'); if (name === 'None') throw new TerritoryLookupError('none'); },
    removeUser: async id => { calls.push(`remove ${id}`); },
  }));
  await state.load('t1');
  assert.equal(state.editable, true);
  assert.equal(await state.addUser(), false);
  assert.equal(state.actionError, 'setup.territories.usernameRequired');
  Object.assign(state, { username: ' nobody ', role: 'Rep' });
  assert.equal(await state.addUser(), false);
  assert.equal(state.actionError, 'setup.territories.userNotFound');
  assert.equal(state.username, ' nobody ', 'what was typed stays for a correction');
  state.username = 'twice';
  assert.equal(await state.addUser(), false);
  assert.equal(state.actionError, 'setup.territories.alreadyAssigned');
  state.username = 'ada@example.invalid';
  assert.equal(await state.addUser(), true);
  assert.equal(state.username + state.role + state.actionError, '');
  state.accountName = 'Acme';
  assert.equal(await state.addAccount(), false);
  assert.equal(state.actionError, 'setup.territories.accountSeveral');
  state.accountName = 'None';
  assert.equal(await state.addAccount(), false);
  assert.equal(state.actionError, 'setup.territories.accountNotFound');
  assert.equal(await state.removeUser(state.detail!.users[0]!), true);
  assert.deepEqual(calls, ['user t1 nobody Rep', 'user t1 twice Rep', 'user t1 ada@example.invalid Rep', 'remove u1']);
});

test('a territory of an archived model is read-only, and a missing one says so', async () => {
  const archived = new TerritoryDetailState(t, fakeApi({ detail: async () => detail('Archived') }));
  await archived.load('t1');
  assert.equal(archived.editable, false);
  const gone = new TerritoryDetailState(t, fakeApi({ detail: async () => null }));
  await gone.load('t9');
  assert.equal(gone.missing, true);
  assert.equal(gone.detail, null);
});

test('the client quotes what is typed and reads the territory objects with SOQL', async () => {
  assert.equal(quote(`O'Brien \\ Co`), `'O\\'Brien \\\\ Co'`);
  const seen: string[] = [];
  const api = territoriesApi(async (path, method = 'GET', data) => {
    seen.push(`${method} ${decodeURIComponent(path)}${data ? ' ' + JSON.stringify(data) : ''}`);
    if (path.startsWith('query?q=') && decodeURIComponent(path).includes('FROM Account')) return { records: [{ Id: '001A' }] };
    if (path.startsWith('query?q=') && decodeURIComponent(path).includes('FROM User ')) return { records: [] };
    return { records: [] };
  });
  await api.addAccount('0MI1', `Bob's`);
  await assert.rejects(api.addUser('0MI1', 'x@example.invalid', ''), TerritoryLookupError);
  await api.setState('0MA1', 'Active');
  assert.deepEqual(seen, [
    `GET query?q=SELECT Id FROM Account WHERE Name = 'Bob\\'s' LIMIT 2`,
    `POST sobjects/ObjectTerritory2Association {"ObjectId":"001A","Territory2Id":"0MI1","AssociationCause":"Territory2Manual"}`,
    `GET query?q=SELECT Id FROM User WHERE Username = 'x@example.invalid'`,
    `PATCH sobjects/Territory2Model/0MA1 {"State":"Active"}`,
  ]);
});

test('territories follows query locators across pages', async t => {
  Object.defineProperty(globalThis, 'location', { configurable: true, value: { origin: 'https://example.test' } });
  t.after(() => Reflect.deleteProperty(globalThis, 'location'));
  const client = territoriesApi(async path => path.startsWith('query?')
    ? { records: [{ Id: 'a', Name: 'A' }], nextRecordsUrl: '/services/data/v65.0/query/page2' }
    : (assert.equal(path, 'query/page2'), { records: [{ Id: 'b', Name: 'B' }] }));
  assert.deepEqual((await client.territories('model')).map(row => row.id), ['a', 'b']);
});
