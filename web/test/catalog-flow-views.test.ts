import test from 'node:test';
import assert from 'node:assert/strict';

// The flow views stay out of every object list (Home, Setup and the report builder all read the catalog).
test('the object catalog drops FlowDefinitionView and FlowVersionView and keeps ordinary objects', async t => {
  const { startServer } = await import('./support/sfc-renderer.ts');
  const server = await startServer(t);
  const session = await server.ssrLoadModule('/src/session.ts');
  const { loadObjects, objects } = await server.ssrLoadModule('/src/app/catalog.ts');
  const original = globalThis.fetch;
  const summary = (name: string, queryable = true) => ({ name, label: name, labelPlural: name, queryable, searchable: true });
  globalThis.fetch = async path => String(path).endsWith('/session/token')
    ? Response.json({ accessToken: 'mock', expiresIn: 300, user: {} })
    : Response.json({ sobjects: [summary('Account'), summary('FlowDefinitionView'), summary('flowversionview'), summary('FLOWVERSIONVIEW'),
      summary('FlowDefinitionViewer'), summary('Hidden__c', false)] });
  t.after(() => { session.endSession(); globalThis.fetch = original; });
  await session.bootstrap();
  const loaded: { name: string }[] = await loadObjects();
  assert.deepEqual(loaded.map(o => o.name), ['Account', 'FlowDefinitionViewer']);
  assert.deepEqual((objects.value as { name: string }[]).map(o => o.name), ['Account', 'FlowDefinitionViewer']);
});
