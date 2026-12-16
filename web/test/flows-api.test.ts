import test, { afterEach } from 'node:test';
import assert from 'node:assert/strict';
import { api, ApiError } from '../src/api.ts';
import { bootstrap, signOut } from '../src/session.ts';

const original = globalThis.fetch;
afterEach(async () => { globalThis.fetch = async () => new Response(null, { status: 204 }); await signOut(); globalThis.fetch = original; });
type Handler = (path: string, init?: RequestInit) => Response | Promise<Response>;
async function serve(handler: Handler) {
  globalThis.fetch = async (path, init) => String(path).endsWith('/session/token')
    ? Response.json({ accessToken: 'mock', expiresIn: 300, user: {} })
    : String(path).endsWith('/session/logout') ? new Response(null, { status: 204 }) : handler(String(path), init);
  await bootstrap();
}

test('a refused flow activation keeps its code, message and report', async () => {
  const reason = { element: 'recordUpdates', name: 'U', code: 'runtime-missing', message: 'Not runnable yet' };
  await serve(() => Response.json({ errorCode: 'FLOW_NOT_SUPPORTED', message: "This flow version can't be activated", report: { supported: false, reasons: [reason] } }, { status: 409 }));
  await assert.rejects(api('candidate/flows/X/versions/1/activate', 'POST'), (error: unknown) => {
    assert.ok(error instanceof ApiError);
    assert.equal(error.status, 409);
    assert.equal(error.code, 'FLOW_NOT_SUPPORTED');
    assert.equal(error.message, "This flow version can't be activated");
    assert.equal(error.flowReport?.supported, false);
    assert.equal(error.flowReport?.reasons.length, 1);
    assert.deepEqual(error.flowReport?.reasons[0], reason);
    return true;
  });
});

test('a refusal whose report has no reasons list carries no report', async () => {
  await serve(() => Response.json({ errorCode: 'FLOW_NOT_SUPPORTED', message: "This flow version can't be activated", report: { supported: false } }, { status: 409 }));
  await assert.rejects(api('candidate/flows/X/versions/1/activate', 'POST'), (error: unknown) => {
    assert.ok(error instanceof ApiError);
    assert.equal(error.status, 409);
    assert.equal(error.code, 'FLOW_NOT_SUPPORTED');
    assert.equal(error.flowReport, undefined);
    return true;
  });
});

test('a flow error list keeps its code and message', async () => {
  await serve(() => Response.json([{ errorCode: 'NOT_FOUND', message: 'Flow not found' }], { status: 404 }));
  await assert.rejects(api('candidate/flows/Nope'), (error: unknown) => {
    assert.ok(error instanceof ApiError);
    assert.equal(error.status, 404);
    assert.equal(error.code, 'NOT_FOUND');
    assert.equal(error.message, 'Flow not found');
    assert.equal(error.flowReport, undefined);
    return true;
  });
});
