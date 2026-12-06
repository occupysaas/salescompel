import test from 'node:test';
import assert from 'node:assert/strict';
import { bootstrap, signOut } from '../src/session.ts';
import { statusOptions, addMember } from '../src/records/campaign-member.ts';

test('loads campaign-specific choices and posts the selected person and status', async t => {
  const campaign = '701000000000001AAA', person = '003000000000001AAA';
  let duplicate = false;
  let body: unknown, query = '';
  t.mock.method(globalThis, 'fetch', async (path: string, init?: RequestInit) => {
    if (path.includes('/query?')) {
      query = decodeURIComponent(path.split('?q=')[1]!);
      return Response.json({ records: [{ Label: 'First', IsDefault: false }, { Label: 'Invited', IsDefault: true }] });
    }
    if (path.endsWith('/sobjects/CampaignMember')) {
      assert.equal(init?.method, 'POST');
      body = JSON.parse(String(init?.body));
      return duplicate ? Response.json([{ errorCode: 'DUPLICATE_VALUE', message: 'Already a campaign member.' }], {status: 400}) : Response.json({ id: 'member' });
    }
    return Response.json({ accessToken: 'mock', expiresIn: 300, user: { id: 'u' } });
  });
  await bootstrap();
  try {
    const options = await statusOptions(campaign);
    assert.equal(query, `SELECT Label,IsDefault FROM CampaignMemberStatus WHERE CampaignId = '${campaign}' ORDER BY SortOrder`);
    assert.deepEqual(options.labels, ['First', 'Invited']);
    assert.equal(options.selected, 'Invited');
    for (const object of ['Lead', 'Contact'] as const) {
      await addMember(campaign, object, person, options.selected);
      assert.deepEqual(body, { CampaignId: campaign, [object + 'Id']: person, Status: 'Invited' });
    }
    duplicate = true;
    await assert.rejects(addMember(campaign, 'Contact', person, 'First'), {message: 'Already a campaign member.'});
  } finally { await signOut(); }
});
