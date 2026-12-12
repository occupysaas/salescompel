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
