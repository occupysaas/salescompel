import test from 'node:test';
import assert from 'node:assert/strict';
import { loadActivities, newActivityDefaults } from '../src/records/activity-state.ts';

const id = '001000000000001AAA';
test('Account rolls up activities and sorts open and past tasks and events', async () => {
  const lists = await loadActivities('Account', id, async path => {
    const q = decodeURIComponent(path);
    assert.ok(q.includes(`WhatId = '${id}' OR AccountId = '${id}'`));
    for (const field of ['Who.Name', 'What.Name', 'What.Type', 'Owner.Name']) assert.ok(q.includes(field));
    return { records: q.includes('FROM Task') ? [
      { Id: 'undated', IsClosed: false }, { Id: 'due', IsClosed: false, ActivityDate: '2025-01-01' },
      { Id: 'closed', IsClosed: true, ActivityDate: '2025-02-01' },
    ] : [
      { Id: 'future', StartDateTime: '2099-01-01', EndDateTime: '2099-01-02' },
      { Id: 'past', StartDateTime: '2000-01-01', EndDateTime: '2000-01-02' },
    ] };
  });
  assert.deepEqual(lists.open.map(r => r.id), ['due', 'future', 'undated']);
  assert.deepEqual(lists.history.map(r => r.id), ['closed', 'past']);
});

test('call defaults and Lead and Contact prefill', () => {
  assert.deepEqual(newActivityDefaults('call', 'Account', id, '2026-12-11'), {
    WhatId: id, Status: 'Completed', TaskSubtype: 'Call', ActivityDate: '2026-12-11',
  });
  for (const object of ['Contact', 'Lead']) assert.deepEqual(newActivityDefaults('event', object, id, ''), { WhoId: id });
});

test('Lead filters on Who and an event ending now is open', async t => {
  const end = '2026-03-01T17:00:00Z';
  t.mock.timers.enable({ apis: ['Date'], now: Date.parse(end) });
  const { open, history } = await loadActivities('Lead', id, async path => {
    const q = decodeURIComponent(path);
    assert.ok(q.includes(`WHERE WhoId = '${id}'`));
    return { records: q.includes('FROM Event') ? [{
      Id: 'event', Subject: 'Demo', Who: { Name: 'Ada' }, What: { Name: 'Acme', Type: 'Account' },
      Owner: { Name: 'Bo' }, StartDateTime: '2026-03-01T16:30:00Z', EndDateTime: end, DurationInMinutes: 30,
    }] : [] };
  });
  assert.deepEqual(history, []);
  assert.deepEqual(open, [{ id: 'event', kind: 'event', subject: 'Demo', who: 'Ada', what: 'Acme',
    owner: 'Bo', date: '2026-03-01T16:30:00Z', status: '30', path: '/r/Event/event' }]);
});

test('a failed Event query preserves Tasks and inaccessible objects produce no error', async () => {
  const { ApiError } = await import('../src/api.ts');
  for (const code of ['INVALID_TYPE', 'SERVER_UNAVAILABLE']) {
    const lists = await loadActivities('Account', id, async path => {
      if (decodeURIComponent(path).includes('FROM Event')) throw new ApiError(400, code);
      return { records: [{ Id: 'task', IsClosed: false }] };
    });
    assert.deepEqual(lists.open.map(row => row.id), ['task']);
  }
  assert.deepEqual(await loadActivities('Account', id, async () => { throw new ApiError(400, 'INVALID_TYPE'); }), { open: [], history: [] });
});

test('a refusal for volume of one activity query is an error, not a shorter list', async () => {
  const { ApiError } = await import('../src/api.ts');
  for (const object of ['FROM Task', 'FROM Event']) {
    const refusal = new ApiError(403, 'REQUEST_LIMIT_EXCEEDED');
    await assert.rejects(loadActivities('Account', id, async path => {
      if (decodeURIComponent(path).includes(object)) throw refusal;
      return { records: [] };
    }), e => e === refusal);
  }
});

test('two failed activity queries render a single alert and Retry control', async t => {
  const { mountSfc, startServer } = await import('./support/sfc-renderer.ts');
  const server = await startServer(t);
  const session = await server.ssrLoadModule('/src/session.ts');
  const original = globalThis.fetch;
  globalThis.fetch = async path => String(path).endsWith('/session/token')
    ? Response.json({ accessToken: 'mock', expiresIn: 300, user: {} })
    : Response.json([{ errorCode: 'SERVER_UNAVAILABLE' }], { status: 503 });
  t.after(() => { session.endSession(); globalThis.fetch = original; });
  await session.bootstrap();
  const { createMemoryHistory, createRouter } = await import('vue-router');
  const router = createRouter({ history: createMemoryHistory(), routes: [] });
  const { root } = await mountSfc('/src/records/ActivityLists.vue', { object: 'Account', id }, t, server, app => app.use(router));
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(root.findAll(el => el.props.role === 'alert').length, 1);
  assert.equal(root.find('button').filter(el => el.text === 'app.retry').length, 1);
});

test('the polymorphic lookup groups both controls and displays catalog labels', async t => {
  const { mountSfc, startServer } = await import('./support/sfc-renderer.ts');
  const server = await startServer(t);
  const { objects } = await server.ssrLoadModule('/src/app/catalog.ts');
  objects.value = [{ name: 'Contact', label: 'Kontakt' }, { name: 'Lead', label: 'Interessent' }];
  const { root } = await mountSfc('/src/records/PolyLookupInput.vue', {
    targets: ['Contact', 'Lead'], label: 'Person', fieldName: 'WhoId', modelValue: '', required: false, disabled: true,
  }, t, server);
  const [group] = root.findAll(el => el.props.role === 'group');
  assert.ok(group);
  assert.equal(group.find('label').find(el => el.props.id === group.props['aria-labelledby'])?.text, 'Person');
  assert.equal(group.find('input').length, 1);
  assert.deepEqual(group.find('select')[0]?.options.map(el => [el.props.value, el.text]),
    [['Contact', 'Kontakt'], ['Lead', 'Interessent']]);
});

for (const [zone, now] of [
  ['UTC', '2026-01-14T12:00:00Z'],
  ['America/Los_Angeles', '2026-01-15T01:00:00Z'],
]) {
  test(`all-day events use the viewer's last calendar day in ${zone}`, async t => {
    const previousZone = process.env.TZ;
    process.env.TZ = zone;
    t.after(() => {
      if (previousZone === undefined) delete process.env.TZ;
      else process.env.TZ = previousZone;
    });
    t.mock.timers.enable({ apis: ['Date'], now: Date.parse(now) });
    const event = (start: string, end: string) => ({
      Id: end, ActivityDate: start, EndDateTime: end + 'T00:00:00Z', IsAllDayEvent: true,
    });
    const lists = await loadActivities('Account', id, async path => ({
      records: decodeURIComponent(path).includes('FROM Event') ? [
        event('2026-01-13', '2026-01-13'), event('2026-01-12', '2026-01-14'), event('2026-01-15', '2026-01-15'),
      ] : [],
    }));
    assert.deepEqual(lists.open.map(row => row.id), ['2026-01-14', '2026-01-15']);
    assert.deepEqual(lists.history.map(row => row.id), ['2026-01-13']);
  });
}
