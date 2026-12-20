import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import * as Vue from 'vue';
import { mountSfc, startServer, type FakeElement, type Server } from './support/sfc-renderer.ts';

const id = '003000000000001AAA';
const contract = { Id: '069000000000001AAA', Title: 'Contract', FileType: 'PDF', FileExtension: 'pdf', ContentSize: 2048, LatestPublishedVersionId: '068000000000001AAA', LastModifiedDate: '2026-01-02T10:00:00.000+0000' };
const docs = [contract,
  { Id: '069000000000002AAA', Title: 'Call notes', FileType: 'SNOTE', ContentSize: 20, LatestPublishedVersionId: '068000000000002AAA', LastModifiedDate: '2026-01-01T10:00:00.000+0000' },
  { Id: '069000000000003AAA', Title: 'No version', FileType: 'PDF', ContentSize: 10, LatestPublishedVersionId: null, LastModifiedDate: '2026-01-01T09:00:00.000+0000' },
  { Id: '069000000000004AAA', Title: 'Web link', FileType: 'LINK', ContentSize: 0, LatestPublishedVersionId: '068000000000004AAA', LastModifiedDate: '2026-01-01T08:00:00.000+0000' }];
const uploadedId = '068000000000009AAA';
const settle = () => new Promise(resolve => setImmediate(resolve));
const flush = async () => { for (let i = 0; i < 8; i++) await settle(); await Vue.nextTick(); };
const text = (el: FakeElement): string => el.text + el.children.map(text).join('');
const fakeFile = (name: string, bytes: Uint8Array | number) => {
  const data = typeof bytes === 'number' ? new Uint8Array(bytes) : bytes;
  return { name, size: data.length, arrayBuffer: async () => data.slice().buffer };
};
const state = (server: Server) => server.ssrLoadModule('/src/records/email-attachments-state.ts');

async function mount(t: Parameters<typeof mountSfc>[2], uploadReply: () => Response | Promise<Response> = () => Response.json({ id: uploadedId, success: true, errors: [] }, { status: 201 })) {
  const server = await startServer(t);
  const session = await server.ssrLoadModule('/src/session.ts');
  const saved = globalThis.fetch;
  const uploads: any[] = [], sends: any[] = [];
  globalThis.fetch = async (path, init) => {
    const p = String(path);
    if (p.endsWith('/session/token')) return Response.json({ accessToken: 'mock', expiresIn: 300, user: {} });
    const q = /\/query\?q=(.*)$/.exec(p);
    if (q) {
      const soql = decodeURIComponent(q[1]!);
      if (soql.includes('FROM ContentDocumentLink')) return Response.json({ records: docs.map(d => ({ ContentDocumentId: d.Id })) });
      if (soql.includes('FROM ContentDocument WHERE')) return Response.json({ records: docs });
      return Response.json({ records: [] });
    }
    if (p.endsWith('/sobjects/ContentVersion')) { uploads.push(JSON.parse(String(init?.body))); return uploadReply(); }
    sends.push(JSON.parse(String(init?.body)));
    return Response.json([{ actionName: 'emailSimple', errors: null, isSuccess: true }]);
  };
  t.after(() => { session.endSession(); globalThis.fetch = saved; });
  await session.bootstrap();
  const exposed = Vue.ref<{ open(): void }>();
  const mounted = await mountSfc('/src/records/EmailDialog.vue', { ref: exposed, object: 'Contact', id, email: 'ada@example.com' }, t, server);
  const [dialog, leave] = mounted.root.find('dialog') as [FakeElement, FakeElement];
  exposed.value!.open(); await flush();
  const boxes = () => dialog.findAll(el => el.tag === 'input' && el.props.type === 'checkbox');
  const check = async (box: FakeElement, checked: boolean) => { const target = { checked }; box.props.onChange({ target }); await Vue.nextTick(); return target.checked; };
  const fileInput = () => dialog.findAll(el => el.tag === 'input' && el.props.type === 'file')[0]!;
  const choose = async (file: ReturnType<typeof fakeFile>) => { const done = fileInput().props.onChange({ target: { files: [file], value: file.name } }); await flush(); await done; await flush(); };
  const live = () => dialog.findAll(el => el.props['aria-live'] === 'polite')[0]!;
  const send = async () => { dialog.find('form')[0]!.props.onSubmit({ preventDefault() {} }); await flush(); };
  return { ...mounted, server, exposed, dialog, leave, boxes, check, choose, fileInput, live, send, uploads, sends };
}

test('the base64 helper round-trips every byte value and a buffer over 100 KB', async t => {
  const { toBase64 } = await state(await startServer(t));
  const all = Uint8Array.from({ length: 256 }, (_, i) => i);
  assert.equal(toBase64(all), Buffer.from(all).toString('base64'));
  assert.deepEqual(new Uint8Array(Buffer.from(toBase64(all), 'base64')), all);
  const large = Uint8Array.from({ length: 300 * 1024 + 7 }, (_, i) => (i * 31) % 256);
  assert.equal(toBase64(large), Buffer.from(large).toString('base64'));
  assert.equal(toBase64(new Uint8Array(0)), '');
});

test('the limits refuse a file too big to upload, an 11th file and a total over 25 MiB', async t => {
  const { MAX_UPLOAD_BYTES, MAX_ATTACHMENTS, MAX_TOTAL_BYTES, addRefusal, uploadRefusal, listRefusal, titleOf } = await state(await startServer(t));
  assert.equal(MAX_UPLOAD_BYTES, 783360);
  assert.equal(MAX_ATTACHMENTS, 10);
  assert.equal(MAX_TOTAL_BYTES, 25 * 1024 * 1024);
  const item = (size: number, i = 0) => ({ id: `068${String(i).padStart(15, '0')}`, title: `f${i}`, size });
  assert.equal(uploadRefusal([], MAX_UPLOAD_BYTES), undefined);
  assert.equal(uploadRefusal([], MAX_UPLOAD_BYTES + 1)?.key, 'email.fileTooLarge');
  const full = Array.from({ length: MAX_ATTACHMENTS }, (_, i) => item(1, i));
  assert.equal(addRefusal(full.slice(1), 1), undefined);
  assert.equal(addRefusal(full, 1)?.key, 'email.tooManyFiles');
  assert.equal(addRefusal([item(MAX_TOTAL_BYTES - 1)], 1), undefined);
  assert.equal(addRefusal([item(MAX_TOTAL_BYTES - 1)], 2)?.key, 'email.tooLarge');
  assert.equal(listRefusal(full), undefined);
  assert.equal(listRefusal([...full, item(1, MAX_ATTACHMENTS)])?.key, 'email.tooManyFiles');
  assert.equal(listRefusal([item(MAX_TOTAL_BYTES), item(1, 1)])?.key, 'email.tooLarge');
  assert.equal(titleOf('report.final.pdf'), 'report.final');
  assert.equal(titleOf('README'), 'README');
  assert.equal(titleOf('.env.example'), '.env');
});

test('the state refuses an 11th upload and one past the total without any request', async t => {
  const { AttachmentsState, MAX_ATTACHMENTS, MAX_TOTAL_BYTES } = await state(await startServer(t));
  const posted: unknown[] = [];
  const post = async (path: string, method: string, data: unknown) => {
    assert.equal(path, 'sobjects/ContentVersion'); assert.equal(method, 'POST');
    posted.push(data); return { id: `068${String(posted.length).padStart(15, '0')}` };
  };
  const s = new AttachmentsState(async () => ({ records: [] }), post);
  for (let i = 0; i < MAX_ATTACHMENTS; i++) await s.upload(fakeFile(`f${i}.txt`, 1));
  assert.equal(s.items.length, MAX_ATTACHMENTS);
  await s.upload(fakeFile('eleven.txt', 1));
  assert.equal(posted.length, MAX_ATTACHMENTS, 'the 11th file is not uploaded');
  assert.equal(s.items.length, MAX_ATTACHMENTS);
  assert.equal(s.notice?.key, 'email.tooManyFiles');

  const big = new AttachmentsState(async () => ({ records: [] }), post);
  const before = posted.length;
  assert.equal(big.toggle({ key: 'a', kind: 'file', title: 'Big', type: 'PDF', size: MAX_TOTAL_BYTES - 10, owner: '', modified: '', path: '', versionId: '068000000000101AAA' }, true), true);
  await big.upload(fakeFile('over.txt', 11));
  assert.equal(posted.length, before, 'a file past the total is not uploaded');
  assert.equal(big.notice?.key, 'email.tooLarge');
  assert.equal(big.toggle({ key: 'b', kind: 'file', title: 'Also big', type: 'PDF', size: 11, owner: '', modified: '', path: '', versionId: '068000000000102AAA' }, true), false);
  assert.deepEqual(big.ids, ['068000000000101AAA']);
  await big.upload(fakeFile('fits.txt', 10));
  assert.equal(posted.length, before + 1);
  assert.equal(big.items.length, 2);
});

test('record files are listed; checking one sends its version id, unchecking removes it', async t => {
  const m = await mount(t);
  const shown = text(m.dialog);
  assert.ok(shown.includes('email.recordFiles'));
  assert.ok(shown.includes('Contract'));
  assert.ok(!shown.includes('Call notes'), 'notes are not offered');
  assert.ok(!shown.includes('No version'), 'a file without a version is not offered');
  assert.ok(!shown.includes('Web link'), 'a link has no body to attach and is not offered');
  assert.equal(m.boxes().length, 1);
  assert.equal(await m.check(m.boxes()[0]!, true), true);
  assert.ok(text(m.dialog).includes('email.attachments'));
  assert.ok(m.dialog.find('button').some(b => b.props['aria-label'] === 'email.removeAttachment'));
  assert.equal(await m.check(m.boxes()[0]!, false), false);
  assert.ok(!text(m.dialog).includes('email.attachments'));
  await m.send();
  assert.equal(m.sends.length, 1);
  assert.ok(!('attachmentIdCollection' in m.sends[0].inputs[0]), 'no attachmentIdCollection key with an empty list');
});

test('a checked record file is sent in attachmentIdCollection and makes the dialog dirty', async t => {
  const m = await mount(t);
  await m.check(m.boxes()[0]!, true);
  const x = m.dialog.find('button').find(b => b.props['aria-label'] === 'action.close')!;
  const pending = x.props.onClick(); await Vue.nextTick();
  assert.equal(m.leave.open, true, 'X asks before discarding a chosen file');
  const [, keep] = m.leave.find('button');
  await keep!.props.onClick(); await pending;
  await m.send();
  assert.deepEqual(m.sends[0].inputs[0].attachmentIdCollection, [contract.LatestPublishedVersionId]);
});

test('an upload posts base64 to ContentVersion, announces progress and adds the returned id', async t => {
  let release!: () => void;
  const held = new Promise<void>(resolve => { release = resolve; });
  const m = await mount(t, async () => { await held; return Response.json({ id: uploadedId, success: true, errors: [] }, { status: 201 }); });
  const bytes = new Uint8Array([0, 1, 2, 250, 255]);
  const done = m.fileInput().props.onChange({ target: { files: [fakeFile('quote.v2.pdf', bytes)], value: 'quote.v2.pdf' } });
  await flush();
  assert.ok(text(m.live()).includes('email.uploading'));
  assert.equal(m.live().props.role, 'status');
  release(); await done; await flush();
  assert.deepEqual(m.uploads, [{ Title: 'quote.v2', PathOnClient: 'quote.v2.pdf', VersionData: Buffer.from(bytes).toString('base64') }]);
  assert.ok(!text(m.live()).includes('email.uploading'));
  assert.ok(text(m.dialog).includes('quote.v2'));
  await m.send();
  assert.deepEqual(m.sends[0].inputs[0].attachmentIdCollection, [uploadedId]);
});

test('a file over the upload limit is refused before any request', async t => {
  const m = await mount(t);
  const { MAX_UPLOAD_BYTES } = await state(m.server);
  await m.choose(fakeFile('huge.bin', MAX_UPLOAD_BYTES + 1));
  assert.equal(m.uploads.length, 0);
  assert.ok(text(m.live()).includes('email.fileTooLarge'));
  assert.ok(!text(m.dialog).includes('email.attachments'));
});

test('a failed upload is announced and adds nothing', async t => {
  const m = await mount(t, () => Response.json([{ errorCode: 'INSUFFICIENT_ACCESS', message: 'no' }], { status: 403 }));
  await m.choose(fakeFile('a.txt', 3));
  assert.equal(m.uploads.length, 1);
  assert.ok(text(m.live()).includes('error.INSUFFICIENT_ACCESS'));
  assert.ok(!text(m.dialog).includes('email.attachments'));
});

test('every new email key exists in all five locale files', async () => {
  const keys = ['email.template', 'email.noTemplate', 'email.noFolder', 'email.templatesError', 'email.templateNote', 'email.removeTemplate',
    'email.recordFiles', 'email.filesError', 'email.attachFile', 'email.attachments', 'email.remove', 'email.removeAttachment',
    'email.uploading', 'email.fileTooLarge', 'email.tooManyFiles', 'email.tooLarge'];
  for (const code of ['en_US', 'de', 'fr', 'iw', 'pt_BR']) {
    const messages = JSON.parse(await readFile(new URL(`../../locales/messages/${code}.json`, import.meta.url), 'utf8'));
    for (const key of keys) assert.ok(typeof messages[key] === 'string' && messages[key].trim(), `${code} ${key}`);
    for (const [key, param] of [['email.removeAttachment', '{title}'], ['email.uploading', '{name}'], ['email.fileTooLarge', '{limit}'],
      ['email.tooManyFiles', '{count}'], ['email.tooLarge', '{limit}']] as const) assert.ok(messages[key].includes(param), `${code} ${key} keeps ${param}`);
  }
});
