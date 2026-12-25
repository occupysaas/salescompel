import test from 'node:test';
import assert from 'node:assert/strict';
import { ApiError } from '../src/api.ts';
import { runCards } from '../src/home/home-api.ts';

const part = (statusCode: number, result: unknown) => ({ statusCode, result });
const refused = (statusCode: number, errorCode: string) => part(statusCode, [{ errorCode, message: 'text' }]);

test('sends one batch with every query', async () => {
  const calls: unknown[][] = [];
  const result = await runCards({ open: 'SELECT Id FROM Opportunity', task: "SELECT Id FROM Task WHERE Subject = 'a&b'" }, async (...call: unknown[]) => {
    calls.push(call);
    return { hasErrors: false, results: [part(200, { records: [{ Id: '1' }] }), part(200, { records: [] })] };
  });
  assert.deepEqual(calls, [['composite/batch', 'POST', { haltOnError: false, batchRequests: [
    { method: 'GET', url: 'v65.0/query?q=SELECT%20Id%20FROM%20Opportunity' },
    { method: 'GET', url: "v65.0/query?q=SELECT%20Id%20FROM%20Task%20WHERE%20Subject%20%3D%20'a%26b'" },
  ] }]]);
  assert.deepEqual(result, { open: { state: 'ok', rows: [{ Id: '1' }] }, task: { state: 'ok', rows: [] } });
});

test('each part has its own state', async () => {
  const result = await runCards({ a: 'A', b: 'B', c: 'C', d: 'D', e: 'E' }, async () => ({ results: [
    part(200, { records: [] }), refused(400, 'INVALID_FIELD'), refused(400, 'INVALID_TYPE'), refused(500, 'SERVER_UNAVAILABLE'),
  ] }));
  assert.deepEqual(result, {
    a: { state: 'ok', rows: [] }, b: { state: 'hidden' }, c: { state: 'hidden' }, d: { state: 'error', code: 'SERVER_UNAVAILABLE' },
    e: { state: 'error', code: 'REQUEST_FAILED' },
  });
});

test('more than 25 queries is refused before any request, and none sends nothing', async () => {
  const never = async () => { throw new Error('sent'); };
  await assert.rejects(runCards(Object.fromEntries(Array.from({ length: 26 }, (_, i) => [`q${i}`, 'Q'])), never), /25/);
  assert.deepEqual(await runCards({}, never), {});
});

test('a failed batch rejects', async () => {
  const error = new ApiError(503, 'SERVER_UNAVAILABLE');
  await assert.rejects(runCards({ a: 'A' }, async () => { throw error; }), e => e === error);
});
