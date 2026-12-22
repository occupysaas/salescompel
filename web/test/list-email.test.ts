// List email in the app (Plan 80, Task 13; D80-16, D80-20): choosing people in a Contact or Lead list, the dialog
// that sends one template to them, and the pages that show the lists and the state of each person.
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import * as Vue from 'vue';
import { createRouter, createMemoryHistory, matchedRouteKey } from 'vue-router';
import { appRoutes } from '../src/app/routes.ts';
import { ListSelection, LIST_EMAIL_MAX } from '../src/records/list-selection.ts';
import { LIST_STATUSES, RECIPIENT_STATUSES, SKIP_REASONS, reasonKey, statusKey, summary, type ListEmailDetail } from '../src/records/list-email-state.ts';
import { mountSfc, startServer, type FakeElement } from './support/sfc-renderer.ts';

type Ctx = Parameters<typeof mountSfc>[2];
type Answer = (call: string, body: string | undefined) => Response | undefined;
const text = (el: FakeElement): string => el.text + el.children.map(text).join('');
const flush = async () => { for (let i = 0; i < 6; i++) await new Promise(r => setImmediate(r)); await Vue.nextTick(); };
const button = (root: FakeElement, name: string) => root.find('button').find(b => text(b) === name);
const readCatalog = async (code: string): Promise<Record<string, string>> => JSON.parse(await readFile(new URL(`../../locales/messages/${code}.json`, import.meta.url), 'utf8'));
const personId = (n: number) => `003${String(n).padStart(12, '0')}AAA`;
const people = (from: number, to: number) => Array.from({ length: to - from + 1 }, (_, i) => ({ Id: personId(from + i), Name: `Person ${from + i}` }));
const templates = [{ Id: '00X000000000001AAA', Name: 'Welcome', FolderName: 'Sales', Subject: 'Hi' }];
const view = (over: Partial<ListEmailDetail> = {}): ListEmailDetail => ({
  id: '0LE000000000001AAA', requestId: 'req-00000001', object: 'Contact', templateId: templates[0]!.Id, createdById: '005000000000001AAA',
  createdDate: '2026-12-21T10:00:00.000Z', status: 'Running', total: 0, pending: 0, queued: 0, sent: 0, failed: 0, skipped: 0, unknown: 0, recipients: [], ...over });

// A fake server: the session, the email settings (null: they fail to load), the template query and whatever `answer` adds.
type Settings = { enabled: boolean; sendEmail: boolean } | null;
function serve(ctx: Ctx, answer: Answer, settings: Settings = { enabled: true, sendEmail: true }) {
  const requests: { call: string; body?: string }[] = [];
  ctx.mock.method(globalThis, 'fetch', async (url: string, init?: RequestInit) => {
    const at = String(url).split('/services/data/v65.0/')[1];
    if (!at) return Response.json({ accessToken: 'mock', expiresIn: 300, user: { id: 'u' } });
    const call = `${init?.method ?? 'GET'} ${decodeURIComponent(at)}`, body = init?.body === undefined ? undefined : String(init.body);
    requests.push({ call, ...(body === undefined ? {} : { body }) });
    if (at === 'candidate/email/settings') return settings ? Response.json(settings) : Response.json([{ errorCode: 'UNKNOWN_EXCEPTION', message: 'down' }], { status: 500 });
    if (at.startsWith('query?')) return Response.json({ records: call.includes('FROM EmailTemplate') ? templates : [] });
    return answer(call, body) ?? Response.json([{ errorCode: 'NOT_FOUND', message: 'none' }], { status: 404 });
  });
  return requests;
}
async function session(ctx: Ctx, english = false) {
  const server = await startServer(ctx);
  await (await server.ssrLoadModule('/src/session.ts')).bootstrap();
  if (english) (await server.ssrLoadModule('/src/i18n.ts')).i18n.global.setLocaleMessage('en_US', await readCatalog('en_US'));
  return server;
}

// The list view of `object`, with `rows` loaded and `more` waiting behind "Load more".
async function mountList(ctx: Ctx, object: string, opts: { rows?: Record<string, unknown>[]; more?: Record<string, unknown>[]; settings?: Settings; answer?: Answer; english?: boolean } = {}) {
  const requests = serve(ctx, opts.answer ?? (() => undefined), opts.settings);
  const server = await session(ctx, opts.english);
  const { ObjectListState } = await server.ssrLoadModule('/src/records/list-state.ts');
  const state = Vue.reactive(Object.assign(new ObjectListState(), {
    object, description: { labelPlural: object, createable: false }, sort: 'Name', rows: opts.rows ?? people(1, 3), buffered: opts.more ?? [],
    columns: [{ name: 'Name', label: 'Name', nameField: true, type: 'string' }] }));
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:pathMatch(.*)*', component: {} }] });
  await router.push(`/o/${object}`);
  const { root, focused } = await mountSfc('/src/records/ObjectListView.vue', { state }, ctx, server, app => { app.use(router); });
  await flush();
  const boxes = () => root.find('input').filter(i => i.props.type === 'checkbox');
  const header = () => boxes().find(b => b.props['aria-label'] !== undefined && root.find('th').some(th => th.children.includes(b)));
  const rowBoxes = () => boxes().filter(b => b !== header());
  return {
    root, state, requests, boxes, header, rowBoxes, focused,
    checked: () => rowBoxes().map(b => !!b.props.checked),
    toggle: async (i: number) => { rowBoxes()[i]!.props.onChange({ target: {} }); await Vue.nextTick(); },
    all: async (checked: boolean) => { header()!.props.onChange({ target: { checked } }); await Vue.nextTick(); },
    dialog: () => root.find('dialog').find(d => d.find('form').length || d.findAll(el => el.props['data-result'] !== undefined).length)!,
  };
}

test('ListSelection keeps the order chosen and never holds more than its maximum', () => {
  assert.equal(LIST_EMAIL_MAX, 200);
  const one = new ListSelection();
  const ids = Array.from({ length: 201 }, (_, i) => personId(i));
  const results = ids.map(id => one.toggle(id));
  assert.equal(one.count, 200);
  assert.equal(one.full, true);
  assert.equal(results[199], true);
  assert.equal(results[200], false, 'the 201st is refused');
  assert.equal(one.has(ids[200]!), false);
  assert.equal(one.toggle(ids[0]!), true, 'removing works when full');
  assert.equal(one.full, false);
  const all = new ListSelection();
  all.toggle(ids[5]!);
  assert.equal(all.selectAll(ids), 1);
  assert.equal(all.count, 200);
  assert.deepEqual(all.ids.slice(0, 2), [ids[5], ids[0]], 'already chosen first, the rest in the given order');
  all.unselectAll(ids.slice(0, 10));
  assert.equal(all.count, 190);
  assert.equal(all.has(ids[10]!), true);
  assert.equal(all.has(ids[5]!), false);
  all.clear();
  assert.equal(all.count, 0);
  const small = new ListSelection(2);
  assert.equal(small.selectAll(['a', 'b', 'c', 'a']), 1);
});

test('summary counts who will get it and who was skipped, by reason in a fixed order, unknown reasons last', () => {
  const recipients = [
    { id: '1', status: 'skipped', reason: 'odd-thing' }, { id: '2', status: 'skipped', reason: 'bounced' }, { id: '3', status: 'skipped', reason: 'opted-out' },
    { id: '4', status: 'skipped', reason: 'bounced' }, { id: '5', status: 'pending', reason: null }, { id: '6', status: 'failed', reason: 'error' }];
  assert.deepEqual(summary(view({ pending: 1, queued: 2, sent: 3, failed: 1, unknown: 4, recipients })), {
    toSend: 6, failed: 1, unknown: 4, skipped: [{ reason: 'opted-out', count: 1 }, { reason: 'bounced', count: 2 }, { reason: 'odd-thing', count: 1 }] });
  for (const status of RECIPIENT_STATUSES) assert.equal(statusKey(status), `listEmail.status.${status}`);
  for (const reason of SKIP_REASONS) assert.equal(reasonKey(reason), `listEmail.reason.${reason}`);
  assert.equal(reasonKey('odd-thing'), null);
  assert.equal(reasonKey(null), null);
  assert.equal(statusKey('odd'), null);
});

test('Contact and Lead lists get a checkbox per row and one for the loaded rows, only when the user may send', async ctx => {
  for (const object of ['Contact', 'Lead']) {
    const m = await mountList(ctx, object);
    assert.equal(m.boxes().length, 4, object);
    assert.equal(m.header()!.props['aria-label'], 'listEmail.selectLoaded');
    assert.ok(button(m.root, 'listEmail.send'), 'the send button shows');
    assert.ok(m.root.find('a').some(a => a.props.href === '/list-emails'), 'the history link shows');
  }
});

test('other objects, a user who may not send, email off or unreadable settings: no checkbox at all', async ctx => {
  const cases: [string, Settings | undefined][] = [
    ['Account', undefined], ['Contact', { enabled: true, sendEmail: false }], ['Lead', { enabled: false, sendEmail: true }], ['Contact', null]];
  for (const [object, settings] of cases) {
    const m = await mountList(ctx, object, { settings });
    assert.equal(m.boxes().length, 0, `${object} ${JSON.stringify(settings)}`);
    assert.equal(m.root.findAll(el => el.props['data-list-selection'] !== undefined).length, 0);
    assert.equal(m.root.find('dialog').length, 0);
    assert.equal(m.root.find('th').length, 1, 'the table keeps its own columns only');
  }
});

test('the header checkbox chooses the loaded rows; the choice stays when more load and goes when the view changes', async ctx => {
  const m = await mountList(ctx, 'Contact', { more: people(4, 6) });
  assert.equal(button(m.root, 'listEmail.send')!.props['aria-disabled'], true, 'nothing chosen, nothing to send');
  await m.all(true);
  assert.deepEqual(m.checked(), [true, true, true]);
  assert.equal(m.header()!.props.checked, true);
  assert.equal(button(m.root, 'listEmail.send')!.props['aria-disabled'], false);
  await m.state.more(); await flush();
  assert.equal(m.rowBoxes().length, 6);
  assert.deepEqual(m.checked(), [true, true, true, false, false, false]);
  assert.equal(m.header()!.props.checked, false);
  assert.equal(m.header()!.props.indeterminate, true);
  await m.toggle(4);
  assert.deepEqual(m.checked(), [true, true, true, false, true, false]);
  await m.all(false);
  assert.deepEqual(m.checked(), [false, false, false, false, false, false], 'unchecking the header drops the loaded rows');
  await m.toggle(0); await m.toggle(5);
  m.state.views.selected = { id: 'other', builtin: null, ownedByMe: true, label: 'Other', developerName: 'Other', visibility: 'Private', filterScope: 'Everything', columns: ['Name'], filters: [], sortField: 'Name', sortDirection: 'ASC' };
  await flush();
  assert.deepEqual(m.checked(), [false, false, false, false, false, false], 'a new view starts with nothing chosen');
});

test('at 200 chosen the other rows can’t be chosen, and a header choice that was cut short says so', async ctx => {
  const m = await mountList(ctx, 'Lead', { rows: people(1, 201) });
  assert.equal(m.root.findAll(el => text(el) === 'listEmail.limitReached').length, 0);
  await m.all(true);
  const checked = m.checked();
  assert.equal(checked.filter(Boolean).length, 200);
  assert.equal(checked[200], false, 'the last row did not fit');
  assert.equal(m.rowBoxes()[200]!.props.disabled, true);
  assert.equal(m.rowBoxes()[0]!.props.disabled, false, 'a chosen row can still be taken out');
  const note = m.root.find('p').find(p => text(p) === 'listEmail.limitReached');
  assert.equal(note?.props.role, 'status');
  await m.toggle(0);
  assert.equal(m.rowBoxes()[200]!.props.disabled, false, 'below the limit again');
});

test('at the limit a click on the part-checked header adds nothing and the box shows part-checked again, not checked', async ctx => {
  const m = await mountList(ctx, 'Lead', { rows: people(1, 250) });
  await m.all(true);
  assert.equal(m.checked().filter(Boolean).length, 200);
  assert.equal(m.header()!.props.indeterminate, true);
  assert.equal(m.header()!.props.checked, false);
  // The browser has already turned the box checked when the change event runs.
  const target = { checked: true, indeterminate: false };
  m.header()!.props.onChange({ target }); await Vue.nextTick();
  assert.equal(m.checked().filter(Boolean).length, 200, 'nothing more was chosen');
  assert.equal(target.checked, false);
  assert.equal(target.indeterminate, true);
});

test('the limit note is one status region that stays mounted, filled at the limit and emptied below it', async ctx => {
  const m = await mountList(ctx, 'Lead', { rows: people(1, 201) });
  const regions = () => m.root.findAll(el => el.props['data-limit'] !== undefined);
  assert.equal(regions().length, 1, 'the region is there before the limit is hit');
  const region = regions()[0]!;
  assert.equal(region.props.role, 'status');
  assert.equal(text(region), '');
  await m.all(true);
  assert.equal(regions()[0], region, 'the same region is filled');
  assert.equal(text(region), 'listEmail.limitReached');
  await m.toggle(0);
  assert.equal(regions()[0], region, 'it stays mounted');
  assert.equal(text(region), '', 'a smaller choice empties it');
});

test('each row checkbox is named after the row', async ctx => {
  const m = await mountList(ctx, 'Contact', { english: true, rows: [{ Id: personId(1), Name: 'Ada Lovelace' }, { Id: personId(2), Name: null }] });
  const english = await readCatalog('en_US');
  assert.equal(m.rowBoxes()[0]!.props['aria-label'], english['listEmail.selectRow']!.replace('{name}', '\u2068Ada Lovelace\u2069'));
  assert.equal(m.rowBoxes()[1]!.props['aria-label'], english['listEmail.selectRow']!.replace('{name}', `\u2068${personId(2)}\u2069`), 'no name: the ID');
  assert.equal(m.header()!.props['aria-label'], english['listEmail.selectLoaded']);
});

// The dialog, opened from the list view with people chosen there.
const created = (body: string) => {
  const input = JSON.parse(body);
  return Response.json(view({ requestId: input.requestId, total: 5, pending: 3, skipped: 2, recipients: [
    ...input.recipientIds.slice(0, 3).map((id: string) => ({ id, status: 'pending', reason: null })),
    { id: personId(8), status: 'skipped', reason: 'opted-out' }, { id: personId(9), status: 'skipped', reason: 'bounced' }] }), { status: 201 });
};
async function openDialog(ctx: Ctx, answer: Answer, english = false) {
  const m = await mountList(ctx, 'Contact', { answer, english });
  await m.toggle(2); await m.toggle(0);
  const opener = button(m.root, english ? (await readCatalog('en_US'))['listEmail.send']! : 'listEmail.send')!;
  opener.focus(); opener.props.onClick(); await flush();
  const dialog = m.dialog();
  const choose = async () => { dialog.find('select')[0]!.props.onChange({ target: { value: templates[0]!.Id } }); await Vue.nextTick(); };
  const submit = async () => { dialog.find('form')[0]!.props.onSubmit({ preventDefault() {} }); await flush(); };
  const send = () => dialog.findAll(el => el.props['data-send'] !== undefined)[0];
  const posts = () => m.requests.filter(r => r.call === 'POST candidate/listEmails').map(r => JSON.parse(r.body!));
  return { ...m, dialog, choose, submit, send, posts };
}

test('Send posts exactly the request, the object, the template and the chosen IDs in the order chosen', async ctx => {
  const d = await openDialog(ctx, (call, body) => call === 'POST candidate/listEmails' ? created(body!) : undefined);
  assert.equal(d.dialog.open, true);
  assert.equal(d.send()!.props.disabled, true, 'no template, no Send');
  await d.choose();
  assert.equal(d.send()!.props.disabled, false);
  await d.submit();
  const [posted] = d.posts();
  assert.deepEqual(Object.keys(posted).sort(), ['object', 'recipientIds', 'requestId', 'templateId']);
  assert.deepEqual({ ...posted, requestId: '' }, { requestId: '', object: 'Contact', templateId: templates[0]!.Id, recipientIds: [personId(3), personId(1)] });
  assert.match(posted.requestId, /^[A-Za-z0-9-]{8,64}$/);
  assert.deepEqual(d.checked(), [true, false, true]);
  button(d.dialog, 'action.close')!.props.onClick(); await flush();
  assert.equal(d.focused(), button(d.root, 'listEmail.send'));
  assert.deepEqual(d.checked(), [false, false, false], 'a sent list clears the choice');
});

test('a retry after an error keeps the requestId; closing and opening again makes a new one', async ctx => {
  const answers = [
    Response.json([{ errorCode: 'UNKNOWN_EXCEPTION', message: 'broken' }], { status: 500 }),
    Response.json([{ errorCode: 'MASS_MAIL_LIMIT_EXCEEDED', message: 'Over the daily limit for list email.' }], { status: 400 })];
  const d = await openDialog(ctx, (call, body) => call === 'POST candidate/listEmails' ? answers.shift() ?? created(body!) : undefined);
  await d.choose();
  await d.submit();
  assert.equal(d.dialog.open, true, 'an error keeps the dialog open');
  await d.submit();
  const alert = d.dialog.find('p').find(p => p.props.role === 'alert');
  assert.equal(text(alert!).trim(), 'error.MASS_MAIL_LIMIT_EXCEEDED');
  const [first, second] = d.posts();
  assert.equal(first.requestId, second.requestId);
  button(d.dialog, 'action.cancel')!.props.onClick(); await flush();
  assert.equal(d.dialog.open, false);
  button(d.root, 'listEmail.send')!.props.onClick(); await flush();
  assert.equal(d.dialog.open, true);
  await d.choose();
  await d.submit();
  const third = d.posts()[2];
  assert.notEqual(third.requestId, first.requestId);
  assert.match(third.requestId, /^[A-Za-z0-9-]{8,64}$/);
});

test('after sending, the dialog says how many will be sent and who was skipped, by reason, and offers only Close', async ctx => {
  const d = await openDialog(ctx, (call, body) => call === 'POST candidate/listEmails' ? created(body!) : undefined, true);
  const english = await readCatalog('en_US');
  await d.choose();
  await d.submit();
  const result = d.dialog.findAll(el => el.props['data-result'] !== undefined)[0]!;
  assert.equal(result.props.role, 'status');
  assert.ok(text(result).includes(english['listEmail.willSend']!.replace('{count}', '3')));
  const reasons = Object.fromEntries(result.find('li').map(li => [li.props['data-reason'], text(li)]));
  const line = (reason: string) => english['listEmail.skippedFor']!.replace('{reason}', `\u2068${english[`listEmail.reason.${reason}`]}\u2069`).replace('{count}', '1');
  assert.deepEqual(reasons, { 'opted-out': line('opted-out'), bounced: line('bounced') });
  assert.ok(result.find('a').some(a => a.props.href === `/list-emails/${view().id}`));
  assert.equal(d.send(), undefined, 'Send is gone');
  assert.deepEqual(d.dialog.find('footer')[0]!.find('button').map(text), [english['action.close']]);
});

test('the result fills a live region that was there before sending, and focus moves to its link', async ctx => {
  const d = await openDialog(ctx, (call, body) => call === 'POST candidate/listEmails' ? created(body!) : undefined);
  const regions = () => d.dialog.findAll(el => el.props['data-result'] !== undefined);
  assert.equal(regions().length, 1, 'the live region is there before sending');
  const region = regions()[0]!;
  assert.equal(region.props.role, 'status');
  assert.equal(text(region).trim(), '');
  await d.choose();
  d.send()!.focus();
  await d.submit();
  assert.equal(regions()[0], region, 'the same region is filled');
  assert.ok(text(region).includes('listEmail.willSend'));
  const link = region.find('a')[0];
  assert.ok(link);
  assert.equal(d.focused(), link, 'focus is not lost with the Send button');
});

// The pages, at their real addresses with route modals installed.
async function mountPage(ctx: Ctx, path: string, component: string, props: Record<string, unknown>, answer: Answer) {
  const requests = serve(ctx, answer);
  const server = await session(ctx);
  const { installRouteModals } = await server.ssrLoadModule('/src/app/route-modal.ts');
  const router = createRouter({ history: createMemoryHistory(), routes: appRoutes({}) });
  const history = { state: {} as Record<string, unknown>, replaceState(state: Record<string, unknown>) { this.state = state; } };
  installRouteModals(router, { describe: async () => ({ fields: [] }), history });
  await router.push(path);
  (globalThis as any).window = Object.create(globalThis, { addEventListener: { value() {} }, removeEventListener: { value() {} } });
  const record = router.currentRoute.value.matched.at(-1)!;
  const shell = await mountSfc(`/src/records/${component}.vue`, props, ctx, server, app => { app.use(router); app.provide(matchedRouteKey, Vue.computed(() => record)); });
  ctx.after(() => { delete (globalThis as any).window; });
  await flush();
  return { ...shell, requests, router };
}

const allStates = view({ id: '0LE000000000002AAA', status: 'Sent', total: 15, sent: 1, failed: 1, unknown: 1, skipped: 11, pending: 1, queued: 1, recipients: [
  ...RECIPIENT_STATUSES.filter(s => s !== 'skipped').map((status, i) => ({ id: personId(i), status, reason: status === 'failed' ? 'error' : null })),
  ...SKIP_REASONS.map((reason, i) => ({ id: personId(20 + i), status: 'skipped', reason })),
  { id: personId(40), status: 'skipped', reason: 'odd-thing' }, { id: personId(41), status: 'skipped', reason: '<img src=x onerror=1>' }] });

test('the detail shows a state and a reason label per person, unknown codes as text, and the unknown hint', async ctx => {
  const { root, requests } = await mountPage(ctx, `/list-emails/${allStates.id}`, 'ListEmailDetail', { id: allStates.id }, call => call.startsWith('GET candidate/listEmails/') ? Response.json(allStates) : undefined);
  assert.deepEqual(requests.map(r => r.call), [`GET candidate/listEmails/${allStates.id}`]);
  const cells = root.find('td').map(text);
  for (const status of RECIPIENT_STATUSES) assert.ok(cells.includes(`listEmail.status.${status}`), status);
  for (const reason of SKIP_REASONS) assert.ok(cells.includes(`listEmail.reason.${reason}`), reason);
  const raw = root.findAll(el => el.props['data-raw'] !== undefined).map(text);
  assert.deepEqual(raw, ['odd-thing', '<img src=x onerror=1>']);
  assert.equal(root.find('img').length, 0, 'no markup is rendered');
  assert.ok(root.find('a').some(a => a.props.href === `/r/Contact/${personId(0)}`), 'each person links to their record');
  assert.equal(root.findAll(el => el.props['data-unknown-hint'] !== undefined).length, 1);
});

test('the unknown hint shows only with an unknown person, and Refresh loads the list again', async ctx => {
  let answer = view({ status: 'Running', total: 1, pending: 1, recipients: [{ id: personId(1), status: 'pending', reason: null }] });
  const { root, requests } = await mountPage(ctx, `/list-emails/${answer.id}`, 'ListEmailDetail', { id: answer.id }, call => call.startsWith('GET candidate/listEmails/') ? Response.json(answer) : undefined);
  const hint = () => root.findAll(el => el.props['data-unknown-hint'] !== undefined).length;
  assert.equal(hint(), 0);
  answer = view({ status: 'Sent', total: 1, unknown: 1, recipients: [{ id: personId(1), status: 'unknown', reason: null }] });
  button(root, 'listEmail.refresh')!.props.onClick(); await flush();
  assert.equal(requests.length, 2);
  assert.equal(hint(), 1);
});

test('a list the user can’t see is not found', async ctx => {
  const { root } = await mountPage(ctx, '/list-emails/0LE000000000009AAA', 'ListEmailDetail', { id: '0LE000000000009AAA' }, () => undefined);
  assert.ok(text(root).includes('app.notFoundHint'));
  assert.ok(root.find('h2').some(h => text(h).startsWith('app.notFound')));
});

test('the list page links each list to its detail and says when there is none', async ctx => {
  const lists = [view(), view({ id: '0LE000000000002AAA', status: 'Sent' })];
  const page = await mountPage(ctx, '/list-emails', 'ListEmails', {}, call => call === 'GET candidate/listEmails' ? Response.json(lists) : undefined);
  assert.deepEqual(page.requests.map(r => r.call), ['GET candidate/listEmails']);
  const links = page.root.find('a').map(a => a.props.href);
  assert.deepEqual(links, lists.map(l => `/list-emails/${l.id}`));
  const cells = page.root.find('td').map(text);
  assert.ok(cells.includes('listEmail.listStatus.Running') && cells.includes('listEmail.listStatus.Sent'));
  assert.equal(page.root.find('p').filter(p => text(p) === 'listEmail.none').length, 0);
  const empty = await mountPage(ctx, '/list-emails', 'ListEmails', {}, call => call === 'GET candidate/listEmails' ? Response.json([]) : undefined);
  const none = empty.root.find('p').find(p => text(p) === 'listEmail.none');
  assert.equal(none?.props.role, 'status');
});

test('every list email message exists in all five catalogs, and Hebrew has its own words', async () => {
  const english = await readCatalog('en_US');
  const named = ['selected', 'send', 'history', 'limitReached', 'selectLoaded', 'selectRow', 'title', 'count', 'oneEach', 'sendNow', 'willSend', 'skippedFor',
    'viewList', 'historyTitle', 'historyHint', 'created', 'object', 'listStatusLabel', 'total', 'toSend', 'none', 'detailTitle', 'refresh', 'unknownHint',
    'people', 'person', 'personStatus', 'reasonLabel'].map(k => `listEmail.${k}`);
  const keys = [...new Set([...named, ...RECIPIENT_STATUSES.map(s => statusKey(s)!), ...SKIP_REASONS.map(r => reasonKey(r)!),
    ...LIST_STATUSES.map(s => `listEmail.listStatus.${s}`), ...Object.keys(english).filter(k => k.startsWith('listEmail.'))])];
  const hebrew = await readCatalog('iw');
  for (const code of ['en_US', 'de', 'fr', 'pt_BR', 'iw']) {
    const catalog = await readCatalog(code);
    for (const key of keys) assert.ok(typeof catalog[key] === 'string' && catalog[key]!.trim() !== '', `${code}: ${key}`);
  }
  for (const key of keys) assert.notEqual(hebrew[key], english[key], `iw: ${key}`);
});

test('the list emails are a page and a list is a full-page modal over it', () => {
  const router = createRouter({ history: createMemoryHistory(), routes: appRoutes({}) });
  const page = router.resolve('/list-emails').matched.at(-1)!;
  assert.equal(page.path, '/list-emails');
  assert.equal(page.meta.modal, undefined);
  const detail = router.resolve('/list-emails/0LE000000000001AAA');
  assert.equal(detail.matched.at(-1)!.path, '/list-emails/:id');
  assert.equal(detail.matched.at(-1)!.meta.modal, 'full');
  assert.equal(detail.params.id, '0LE000000000001AAA');
});

for (const detail of [true, false]) test(`failed refresh clears stale list email ${detail ? 'detail' : 'history'} and offers retry`, async ctx => {
  const row = allStates;
  let fail = false;
  const path = '/list-emails/' + row.id;
  const page = await mountPage(ctx, detail ? path : '/list-emails', detail ? 'ListEmailDetail' : 'ListEmails',
    detail ? { id: row.id } : {}, () => fail ? Response.json([], { status: 500 }) : Response.json(detail ? row : [row]));
  assert.ok(page.root.find('table').length);
  fail = true;
  if (detail) button(page.root, 'listEmail.refresh')!.props.onClick();
  else { await page.router.push(path); await page.router.push('/list-emails'); }
  await flush();
  assert.equal(page.root.find('table').length, 0);
  assert.ok(button(page.root, 'app.retry'));
});

test('X and Escape both confirm before discarding unsaved list-email changes', async ctx => {
  const m = await openDialog(ctx, () => undefined);
  await m.choose();
  for (const action of ['X', 'Escape']) {
    if (action === 'X') m.dialog.find('button')[0]!.props.onClick();
    else m.dialog.props.onCancel({ preventDefault() {} });
    await flush();
    const confirm = m.root.find('dialog').find(d => d.open && d !== m.dialog);
    assert.ok(confirm, action);
    button(confirm, 'form.keepEditing')!.props.onClick();
    await flush();
    assert.equal(m.dialog.open, true);
  }
});
