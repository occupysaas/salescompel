import test from 'node:test';
import assert from 'node:assert/strict';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { readFile } from 'node:fs/promises';
import { createServer } from 'vite';
import { createSSRApp, h } from 'vue';
import { renderToString } from 'vue/server-renderer';

const PARENT = '001000000000001AAA';
const query = async (path: string) => {
  const q = decodeURIComponent(path.replace('query?q=', ''));
  if (q.includes('FROM Note WHERE')) return { records: [{ Id: '002000000000001AAA', Title: 'Classic memo', Owner: { Name: 'Di' }, LastModifiedDate: '2025-12-01' }] };
  if (q.includes('FROM Attachment')) return { records: [{ Id: '00P000000000001AAA', Name: 'logo.png', ContentType: 'image/png', BodyLength: 1536, Owner: { Name: 'Ada' }, LastModifiedDate: '2026-01-03T10:00:00.000+0000' }] };
  if (q.includes('FROM ContentDocumentLink')) return { records: [{ ContentDocumentId: '069000000000001AAA' }, { ContentDocumentId: '069000000000002AAA' }] };
  assert.match(q, /FROM ContentDocument WHERE Id IN \('069000000000001AAA','069000000000002AAA'\)/);
  return { records: [
    { Id: '069000000000001AAA', Title: 'Contract', FileType: 'PDF', FileExtension: 'pdf', ContentSize: 2097152, LatestPublishedVersionId: '068000000000001AAA', Owner: { Name: 'Bo' }, LastModifiedDate: '2026-01-02T10:00:00.000+0000' },
    { Id: '069000000000002AAA', Title: 'Call <b>notes</b>', FileType: 'SNOTE', ContentSize: 20, LatestPublishedVersionId: '068000000000002AAA', Owner: { Name: 'Cy' }, LastModifiedDate: '2026-01-01T10:00:00.000+0000' }] };
};

test('Notes & Attachments lists attachments, files and notes; a note opens read-only as plain text', async () => {
  const server = await createServer({ root: fileURLToPath(new URL('../', import.meta.url)), cacheDir: join(tmpdir(), 'p45-notes-cache'), optimizeDeps: { noDiscovery: true, include: [] }, server: { middlewareMode: true, watch: null, ws: false }, appType: 'custom' });
  try {
    const { NotesState, formatSize, downloadName } = await server.ssrLoadModule('/src/records/notes-state.ts');
    const { default: List } = await server.ssrLoadModule('/src/records/NotesAttachmentsList.vue');
    const { i18n } = await server.ssrLoadModule('/src/i18n.ts');
    const fetched: string[] = [];
    const state = new NotesState(query, async (path: string) => { fetched.push(path); return new Blob(['<script>x</script> hello']); });
    await state.open(PARENT);
    assert.equal(state.error, ''); assert.equal(state.items.length, 4);
    assert.deepEqual(state.items.map((i: { kind: string }) => i.kind), ['attachment', 'file', 'note', 'classic']);
    assert.equal(formatSize(1536), '1.5 KB'); assert.equal(formatSize(2097152), '2 MB'); assert.equal(formatSize(20), '20 B');
    for (const code of ['en_US', 'fr', 'de', 'pt_BR', 'iw']) {
      const messages = JSON.parse(await readFile(new URL(`../../locales/messages/${code}.json`, import.meta.url), 'utf8'));
      i18n.global.setLocaleMessage(code, { ...messages }); i18n.global.locale.value = code;
      for (const k of ['notes.heading', 'notes.title', 'notes.type', 'notes.size', 'notes.owner', 'notes.modified', 'notes.empty', 'notes.note', 'notes.attachment', 'notes.download', 'notes.noteError']) assert.ok(messages[k], `${code} ${k}`);
    }
    i18n.global.locale.value = 'en_US';
    const render = async (s: object) => renderToString(createSSRApp({ render: () => h(List, { id: PARENT, state: s }) }).use(i18n));
    const html = await render(state);
    assert.equal(html.match(/<tr>/g)?.length, 5);
    assert.equal(state.items[3].modified, '2025-12-01');
    assert.match(html, /href="#\/r\/Note\/002000000000001AAA"/);
    assert.match(html, /Classic memo/);
    assert.match(html, /href="\/services\/data\/v65\.0\/sobjects\/Attachment\/00P000000000001AAA\/Body"/);
    assert.match(html, /href="\/services\/data\/v65\.0\/sobjects\/ContentVersion\/068000000000001AAA\/VersionData"/);
    assert.match(html, /1\.5 KB/); assert.match(html, /2 MB/); assert.match(html, /20 B/);
    for (const owner of ['Ada', 'Bo', 'Cy', 'Di']) assert.ok(html.includes(owner));
    assert.match(html, /Notes &amp; Attachments/); assert.doesNotMatch(html, /<b>notes<\/b>/);
    // Clicking the note loads its text and opens the dialog; the text is never markup.
    await state.openNote(state.items[2]);
    assert.deepEqual(fetched, ['sobjects/ContentVersion/068000000000002AAA/VersionData']);
    assert.equal(state.noteText, '<script>x</script> hello');
    const open = await render(state);
    assert.match(open, /<pre[^>]*>&lt;script&gt;x&lt;\/script&gt; hello<\/pre>/);
    state.closeNote(); assert.equal(state.note, null);
    assert.equal(downloadName(state.items[1]), 'Contract.pdf');
    assert.equal(downloadName({ title: 'a.PDF', extension: 'pdf' }), 'a.PDF');
    assert.equal(downloadName(state.items[0]), 'logo.png');
    // Opening a note while the list reloads leaves the list loading flag to its own load.
    let release: () => void = () => {};
    const gate = new Promise<void>(r => { release = r; });
    const slow = new NotesState(async (p: string) => { await gate; return query(p); }, async () => new Blob(['n']));
    const loading = slow.open(PARENT);
    await slow.openNote({ ...state.items[2] });
    release(); await loading;
    assert.equal(slow.loading, false); assert.equal(slow.noteText, 'n');
    // A failed download shows inline and leaves the list and its error alone.
    const dl = new NotesState(query, async () => { throw new Error('x'); });
    await dl.open(PARENT); await dl.download(dl.items[0]);
    assert.equal(dl.error, ''); assert.ok(dl.downloadError); assert.equal(dl.items.length, 4);
    const restricted = new NotesState(async (path: string) => {
      if (decodeURIComponent(path).includes('FROM Note WHERE')) throw new Error('INVALID_TYPE');
      return query(path);
    });
    await restricted.open(PARENT);
    assert.equal(restricted.error, '');
    assert.deepEqual(restricted.items.map((item: { kind: string }) => item.kind), ['attachment', 'file', 'note']);
    // A refusal for volume is an error, not a list without classic notes.
    const { ApiError } = await server.ssrLoadModule('/src/api.ts');
    const refused = new NotesState(async (path: string) => {
      if (decodeURIComponent(path).includes('FROM Note WHERE')) throw new ApiError(403, 'REQUEST_LIMIT_EXCEEDED');
      return query(path);
    });
    await refused.open(PARENT);
    assert.equal(refused.error, 'REQUEST_LIMIT_EXCEEDED');
    // Empty state.
    const empty = new NotesState(async () => ({ records: [] }), async () => new Blob([]));
    await empty.open(PARENT);
    assert.match(await render(empty), /No notes or attachments\./);
    // Errors show their code; bad ids never query.
    const failing = new NotesState(async () => { throw new Error('x'); }, async () => new Blob([]));
    await failing.open(PARENT); assert.ok(failing.error); assert.equal(failing.items.length, 0);
  } finally { await server.close(); }
});
