import test from 'node:test';
import assert from 'node:assert/strict';
import { filterTargets } from '../src/records/lookup-options.ts';
import type { Description } from '../src/api.ts';

test('ID filters suggest records from the correct object and respect ambiguous relationships', async () => {
  const metadata = async (name: string): Promise<Description> => ({
    name, fields: name === 'Contact'
      ? [{ name: 'AccountId', relationshipName: 'Account', referenceTo: ['Account'] }]
      : [{ name: 'OwnerId', relationshipName: 'Owner', referenceTo: ['User', 'Group'] }],
  } as Description);
  assert.deepEqual(await filterTargets('Contact', 'Id'), ['Contact']);
  assert.deepEqual(await filterTargets('Task', 'WhoId', ['Contact', 'Lead']), ['Contact', 'Lead']);
  assert.deepEqual(await filterTargets('Contact', 'Account.Id', undefined, metadata), ['Account']);
  assert.deepEqual(await filterTargets('Contact', 'Account.OwnerId', undefined, metadata), ['User', 'Group']);
  assert.deepEqual(await filterTargets('Account', 'Owner.Id', undefined, metadata), []);
  assert.deepEqual(await filterTargets('Contact', 'AccountId', undefined, async () => { throw Error(); }), []);
});
