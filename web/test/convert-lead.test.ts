import { test, afterEach } from 'node:test';
import assert from 'node:assert/strict';
import { fileURLToPath } from 'node:url';
import { readFile } from 'node:fs/promises';
import { createServer } from 'vite';
import { createSSRApp, h, watch } from 'vue';
import { renderToString } from 'vue/server-renderer';
import { createRouter, createMemoryHistory } from 'vue-router';
import { ConvertState } from '../src/records/convert-state.ts';
import { dialogTabStops } from '../src/records/path-state.ts';
import { bootstrap, signOut } from '../src/session.ts';
const lead = { id: '00Q000000000001AAA', company: 'Acme', name: 'Ada Example' };
const account = '001000000000001AAA', otherAccount = '001000000000002AAA';
const contact = '003000000000001AAA', otherContact = '003000000000002AAA';
const statusQuery = 'GET query?q=SELECT ApiName,MasterLabel FROM LeadStatus WHERE IsConverted = true ORDER BY SortOrder';
const accountQuery = 'GET query?q=SELECT Id,Name FROM Account ORDER BY Name LIMIT 200';
const contactQuery = (id: string) => `GET query?q=SELECT Id,Name FROM Contact WHERE AccountId = '${id}' ORDER BY Name LIMIT 200`;
const conversion = `POST candidate/leads/${lead.id}/convert`;
const accountRead = `GET sobjects/Account/${account}`;
const converted = () => Response.json({ leadId: lead.id, accountId: account, contactId: contact, opportunityId: null, success: true, errors: [] });
const failure = (errorCode: string, fields: string[] = [], status = 400) => Response.json([{ errorCode, message: 'private', fields }], { status });
const originalFetch = globalThis.fetch;
afterEach(async () => { globalThis.fetch = async () => new Response(null, { status: 204 }); await signOut(); globalThis.fetch = originalFetch; });
type Handler = (request: string) => Response | undefined | Promise<Response | undefined>;
/** Records what is sent and answers like the server, unless the handler does. */
async function setup(handler?: Handler) {
  const requests: string[] = [], bodies: unknown[] = [];
  globalThis.fetch = async (path, init) => {
    const url = decodeURIComponent(String(path));
    if (url === '/candidate/session/token') return Response.json({ accessToken: 'mock', expiresIn: 300, user: { id: 'u' } });
    const request = `${init?.method} ${url.replace('/services/data/v65.0/', '')}`;
    requests.push(request);
    if (init?.body) bodies.push(JSON.parse(String(init.body)));
    const handled = await handler?.(request); if (handled) return handled;
    if (request === statusQuery) return Response.json({ records: [{ ApiName: 'Qualified', MasterLabel: 'Qualified label' }, { ApiName: 'Signed', MasterLabel: 'Signed label' }] });
    if (request === accountQuery) return Response.json({ records: [{ Id: account, Name: 'First' }, { Id: otherAccount }] });
    if (request.includes('FROM Contact')) return Response.json({ records: [{ Id: otherContact, Name: 'Grace' }] });
    return request === conversion ? converted() : Response.json({ Id: account });
  };
  await bootstrap();
  return { requests, bodies };
}
async function opened(handler?: Handler) {
  const sent = await setup(handler);
  const state = new ConvertState(); await state.open(lead);
  return { ...sent, state };
}
async function chooseExisting(state: ConvertState) {
  state.setExistingAccount(true); await state.chooseAccount(account);
  state.existingContact = true; state.contactId = contact;
}
function gate() {
  let open!: () => void;
  const passed = new Promise<void>(resolve => { open = resolve; });
  return { open, passed };
}
async function until(done: () => boolean) {
  for (let i = 0; i < 100 && !done(); i++) await new Promise(resolve => setImmediate(resolve));
  assert.ok(done(), 'expected requests were not sent');
}

test('open loads the converted statuses and the accounts in parallel and chooses the first status', async () => {
  const statuses = gate(), accounts = gate();
  const { requests } = await setup(async request => {
    if (request === statusQuery) await statuses.passed;
    if (request === accountQuery) await accounts.passed;
    return undefined;
  });
  const state = new ConvertState();
  const opening = state.open({ ...lead, labels: [{ value: 'Signed', label: 'Described label' }] });
  assert.equal(state.dialogOpen, true); assert.equal(state.loading, true);
  await until(() => requests.length === 2);
  assert.deepEqual([...requests].sort(), [accountQuery, statusQuery].sort());
  state.status = 'Signed';
  assert.equal(await state.submit(), '', 'nothing is sent while loading');
  statuses.open(); accounts.open(); await opening;
  assert.equal(requests.length, 2); assert.equal(state.loading, false); assert.equal(state.error, '');
  assert.deepEqual(state.statuses, [
    { active: true, defaultValue: false, value: 'Qualified', label: 'Qualified label' },
    { active: true, defaultValue: false, value: 'Signed', label: 'Described label' },
  ]);
  assert.equal(state.status, 'Qualified');
  assert.deepEqual(state.accounts, [{ id: account, name: 'First' }, { id: otherAccount, name: otherAccount }]);
});
for (const slowQuery of [statusQuery, accountQuery]) test(`every open starts from the defaults and drops a late answer to: ${slowQuery}`, async () => {
  const slow = gate(); let asked = 0;
  await setup(async request => {
    if (request !== slowQuery || ++asked > 1) return undefined;
    await slow.passed; return Response.json({ records: [{ ApiName: 'Old', MasterLabel: 'Old', Id: 'old', Name: 'Old' }] });
  });
  const state = new ConvertState(); const old = state.open(lead);
  // Whatever does not wait for the slow answer is done before the second open.
  for (let i = 0; i < 20; i++) await new Promise(resolve => setImmediate(resolve));
  Object.assign(state, {
    saving: true, converted: true, error: 'OLD', fieldErrors: { accountId: 'OLD' }, status: 'Old', existingAccount: true, accountId: account, existingContact: true,
    contactId: contact, createOpportunity: false, opportunityName: 'Old', statuses: [{}], accounts: [{}], contacts: [{}],
  });
  const next = { id: '00Q000000000002AAA', company: 'Next', name: 'Grace Example' };
  const current = state.open(next);
  assert.deepEqual({ ...state, version: 0 }, { ...new ConvertState(), ...next, dialogOpen: true, loading: true, version: 0 });
  await current; slow.open(); await old;
  assert.deepEqual(state.statuses.map(s => s.value), ['Qualified', 'Signed']); assert.equal(state.status, 'Qualified');
  assert.deepEqual(state.accounts.map(a => a.id), [account, otherAccount]); assert.equal(state.loading, false);
});
test('without a converted status nothing is sent; without the accounts an ID can still be typed', async () => {
  let answers: Record<string, () => Response> = { [statusQuery]: () => failure('INSUFFICIENT_ACCESS', [], 403) };
  const { state, requests } = await opened(request => answers[request]?.());
  assert.equal(state.error, 'INSUFFICIENT_ACCESS'); assert.equal(state.loading, false); assert.equal(state.accounts.length, 2);
  for (const error of ['INSUFFICIENT_ACCESS', '']) {
    assert.equal(state.error, error); assert.deepEqual(state.statuses, []); assert.equal(state.status, '');
    assert.equal(await state.submit(), ''); assert.ok(!requests.includes(conversion));
    answers = { [statusQuery]: () => Response.json({ records: [] }) }; await state.open(lead);
  }
  answers = { [accountQuery]: () => failure('INSUFFICIENT_ACCESS', [], 403) }; await state.open(lead);
  assert.equal(state.error, ''); assert.equal(state.status, 'Qualified'); assert.deepEqual(state.accounts, []); assert.equal(state.loading, false);
  answers = { [statusQuery]: () => failure('INSUFFICIENT_ACCESS', [], 403) };
  const closed = state.open(lead); state.close(); await closed;
  assert.equal(state.error, '', 'a dialog closed while loading leaves no error on the record page');
});

const bodies: [string, (state: ConvertState) => unknown, Record<string, unknown>][] = [
  ['the defaults', () => {}, { convertedStatus: 'Qualified' }],
  ['another status', s => { s.status = 'Signed'; }, { convertedStatus: 'Signed' }],
  ['an opportunity name', s => { s.opportunityName = '  Big deal '; }, { convertedStatus: 'Qualified', opportunityName: 'Big deal' }],
  ['a blank opportunity name', s => { s.opportunityName = '   '; }, { convertedStatus: 'Qualified' }],
  ['no opportunity after a name was typed', s => { s.opportunityName = 'Big deal'; s.createOpportunity = false; }, { convertedStatus: 'Qualified', doNotCreateOpportunity: true }],
  ['an existing account and contact', chooseExisting, { convertedStatus: 'Qualified', accountId: account, contactId: contact }],
  ['an existing account and a new contact', async s => { await chooseExisting(s); s.existingContact = false; }, { convertedStatus: 'Qualified', accountId: account }],
  ['an existing account left empty', s => { s.setExistingAccount(true); }, { convertedStatus: 'Qualified', accountId: '' }],
  ['an existing contact left empty', async s => { await chooseExisting(s); s.contactId = ''; }, { convertedStatus: 'Qualified', accountId: account, contactId: '' }],
  ['a new account after existing records', async s => { await chooseExisting(s); s.setExistingAccount(false); }, { convertedStatus: 'Qualified' }],
  ['a contact without its account', s => { s.existingContact = true; s.contactId = contact; }, { convertedStatus: 'Qualified' }],
];
for (const [name, choose, body] of bodies) test(`conversion request for ${name}`, async () => {
  const { state, requests, bodies: sent } = await opened();
  await choose(state); await state.submit();
  assert.equal(requests.filter(request => request === conversion).length, 1); assert.deepEqual(sent, [body]);
});
test('a new account takes the existing contact back but keeps the typed IDs', async () => {
  const { state } = await opened(); await chooseExisting(state);
  state.setExistingAccount(false);
  assert.equal(state.existingAccount, false); assert.equal(state.existingContact, false);
  state.setExistingAccount(true);
  assert.equal(state.existingAccount, true); assert.equal(state.existingContact, false);
  assert.equal(state.accountId, account); assert.equal(state.contactId, contact);
});

test('contacts are offered for the chosen account only, and only a plain ID reaches their query', async () => {
  const slow = gate();
  const { state, requests } = await opened(async request => {
    if (request !== contactQuery(account)) return undefined;
    await slow.passed; return Response.json({ records: [{ Id: contact, Name: 'Slow' }] });
  });
  requests.length = 0;
  const first = state.chooseAccount(account); await state.chooseAccount(otherAccount);
  slow.open(); await first;
  assert.deepEqual(requests, [contactQuery(account), contactQuery(otherAccount)]);
  assert.deepEqual(state.contacts, [{ id: otherContact, name: 'Grace' }]);
  state.contactId = otherContact; await state.chooseAccount(otherAccount);
  assert.equal(state.contactId, otherContact, 'the same account keeps its contact');
  requests.length = 0;
  for (const value of ["001' OR Id != '", account.slice(0, 16), '']) {
    state.contactId = otherContact; state.contacts = [{ id: otherContact, name: 'Grace' }];
    const choosing = state.chooseAccount(value);
    assert.equal(state.accountId, value); assert.equal(state.contactId, ''); assert.deepEqual(state.contacts, []);
    await choosing;
  }
  assert.deepEqual(requests, []);
  await state.chooseAccount(account.slice(0, 15)); assert.deepEqual(requests, [contactQuery(account.slice(0, 15))]);
});
test('a refused contact query and answers from before cancel or a new open leave the list alone', async () => {
  let slow = gate(), asked = 0;
  const { state } = await opened(async request => {
    if (request === contactQuery(otherAccount)) return failure('INSUFFICIENT_ACCESS', [], 403);
    if (request !== contactQuery(account) || ++asked % 2 === 0) return undefined;
    await slow.passed; return Response.json({ records: [{ Id: contact, Name: 'Slow' }] });
  });
  await state.chooseAccount(otherAccount); assert.deepEqual(state.contacts, []); assert.equal(state.error, '');
  const reopened = state.chooseAccount(account);
  await state.open(lead); await state.chooseAccount(account);
  slow.open(); await reopened;
  assert.deepEqual(state.contacts, [{ id: otherContact, name: 'Grace' }]);
  slow = gate(); await state.open(lead);
  const cancelled = state.chooseAccount(account); state.cancel();
  slow.open(); await cancelled;
  assert.equal(asked, 3); assert.deepEqual(state.contacts, []);
});

test('a refused conversion keeps every choice and names the field, the missing access or the code', async () => {
  let answer = converted;
  const { state } = await opened(request => request === conversion ? answer() : undefined);
  await chooseExisting(state); state.opportunityName = 'Big deal';
  const choices = () => ({ ...state, version: 0, error: '', fieldErrors: {} });
  const chosen = choices();
  assert.equal(chosen.contactId, contact); assert.equal(chosen.dialogOpen, true);
  const refusals: [string, string[], number, string, Record<string, string>][] = [
    ['INVALID_CROSS_REFERENCE_KEY', ['accountId'], 400, '', { accountId: 'INVALID_CROSS_REFERENCE_KEY' }],
    ['STRING_TOO_LONG', ['Name'], 400, 'STRING_TOO_LONG', {}],
    ['FIELD_INTEGRITY_EXCEPTION', ['convertedStatus', 'contactId', 'opportunityName', 'ownerId'], 400, '',
      { convertedStatus: 'FIELD_INTEGRITY_EXCEPTION', contactId: 'FIELD_INTEGRITY_EXCEPTION', opportunityName: 'FIELD_INTEGRITY_EXCEPTION' }],
    ['INSUFFICIENT_ACCESS_OR_READONLY', [], 403, 'convert.denied', {}],
  ];
  for (const [code, fields, status, error, fieldErrors] of refusals) {
    answer = () => failure(code, fields, status);
    assert.equal(await state.submit(), '', code);
    assert.equal(state.error, error); assert.deepEqual(state.fieldErrors, fieldErrors);
    assert.equal(state.converted, false); assert.equal(state.saving, false); assert.deepEqual(choices(), chosen);
  }
  answer = converted;
  assert.equal(await state.submit(), account); assert.equal(state.error, ''); assert.deepEqual(state.fieldErrors, {});
});
test('a conversion returns its account only if the user can read it', async () => {
  let readable = true;
  const { state, requests } = await opened(request => request === accountRead && !readable ? failure('NOT_FOUND', [], 404) : undefined);
  for (const expected of [account, '']) {
    readable = expected !== ''; requests.length = 0;
    assert.equal(await state.submit(), expected);
    assert.deepEqual(requests, [conversion, accountRead]);
    assert.equal(state.converted, true); assert.equal(state.saving, false); assert.equal(state.error, ''); assert.deepEqual(state.fieldErrors, {});
    await state.open(lead);
  }
});
test('closing keeps the reason why a lead is already converted and clears every other error', async () => {
  let answer = () => failure('CANNOT_UPDATE_CONVERTED_LEAD');
  const { state } = await opened(request => request === conversion ? answer() : undefined);
  assert.equal(await state.submit(), ''); assert.equal(state.converted, true); assert.equal(state.error, 'convert.already'); assert.equal(state.saving, false);
  state.close(); assert.equal(state.dialogOpen, false); assert.equal(state.error, 'convert.already');
  answer = () => failure('INSUFFICIENT_ACCESS_OR_READONLY', [], 403);
  await state.open(lead); await state.submit(); assert.equal(state.error, 'convert.denied');
  state.close(); assert.equal(state.dialogOpen, false); assert.equal(state.error, '');
  answer = () => failure('MALFORMED_ID', ['accountId']);
  await state.open(lead); await state.submit(); assert.deepEqual(state.fieldErrors, { accountId: 'MALFORMED_ID' });
  state.close(); assert.deepEqual(state.fieldErrors, {});
});
test('a refusal of a field that arrives after the browser closed the dialog is left for the record page', async () => {
  const slow = gate();
  const { state, requests } = await opened(async request => { if (request !== conversion) return undefined; await slow.passed; return failure('MALFORMED_ID', ['accountId']); });
  const pending = state.submit(); await until(() => requests.includes(conversion));
  state.close(); assert.equal(state.saving, true); slow.open();
  assert.equal(await pending, ''); assert.equal(state.error, 'MALFORMED_ID'); assert.equal(state.converted, false); assert.equal(state.saving, false);
});

test('a second submit while one is running sends nothing', async () => {
  const slow = gate();
  const { state, requests } = await opened(async request => { if (request === conversion) await slow.passed; return undefined; });
  state.error = 'OLD'; state.fieldErrors = { accountId: 'OLD' };
  const first = state.submit(), second = state.submit();
  assert.equal(state.saving, true); assert.equal(state.error, ''); assert.deepEqual(state.fieldErrors, {});
  await until(() => requests.includes(conversion)); slow.open();
  assert.equal(await second, ''); assert.equal(await first, account);
  assert.equal(requests.filter(request => request === conversion).length, 1); assert.equal(state.saving, false);
});
const late: [string, string, () => Response][] = [
  ['success', conversion, converted], ['refusal', conversion, () => failure('STRING_TOO_LONG', ['Name'])],
  ['refusal of a converted lead', conversion, () => failure('CANNOT_UPDATE_CONVERTED_LEAD')], ['account', accountRead, () => Response.json({ Id: account })],
];
for (const [name, request, answer] of late) test(`after cancel a late ${name} opens and shows nothing`, async () => {
  const slow = gate();
  const { state, requests } = await opened(async sent => { if (sent !== request) return undefined; await slow.passed; return answer(); });
  const pending = state.submit(); await until(() => requests.includes(request));
  state.cancel(); slow.open();
  assert.equal(await pending, ''); assert.equal(state.error, ''); assert.deepEqual(state.fieldErrors, {});
  assert.equal(state.converted, false); assert.equal(state.saving, false);
});
test('a late answer does not end the saving state of a newer dialog', async () => {
  const answers = [gate(), gate()]; let sent = 0;
  const { state } = await opened(async request => { if (request === conversion) await answers[sent++]!.passed; return undefined; });
  const old = state.submit(); await until(() => sent === 1);
  await state.open(lead); assert.equal(state.saving, false);
  const current = state.submit(); await until(() => sent === 2);
  answers[0]!.open(); assert.equal(await old, ''); assert.equal(state.saving, true); assert.equal(state.converted, false);
  answers[1]!.open(); assert.equal(await current, account); assert.equal(state.saving, false);
});

test('a company name that is too long for an opportunity makes the opportunity name required', () => {
  const state = new ConvertState();
  for (const [company, createOpportunity, required] of [
    ['x'.repeat(120), true, false], ['x'.repeat(121), true, true], ['😀'.repeat(120), true, false], ['x'.repeat(121), false, false],
  ] as const) {
    state.company = company; state.createOpportunity = createOpportunity;
    assert.equal(state.nameRequired, required, `${[...company].length} characters, opportunity ${createOpportunity}`);
  }
});
test('the tab stops of the dialog keep the status list and leave out a disabled contact radio', () => {
  const control = (type: string, name = '', checked = false, disabled = false) => ({ type, name, checked, disabled });
  const newAccount = control('radio', 'account', true), newContact = control('radio', 'contact', true), status = control('select-one');
  const others = [control('checkbox', '', true), control('text'), status, control('button'), control('submit')];
  const existingContact = control('radio', 'contact', false, true);
  assert.deepEqual(dialogTabStops([newAccount, control('radio', 'account'), newContact, existingContact, ...others]), [newAccount, newContact, ...others]);
  assert.deepEqual(dialogTabStops([existingContact, status]), [status]);
});

test('the dialog is localized and follows its state; the record page offers it for a lead that can be converted', async () => {
  const server = await createServer({ root: fileURLToPath(new URL('../', import.meta.url)), cacheDir: '/tmp/p37-t6-convert-vite-cache', optimizeDeps: { noDiscovery: true, include: [] }, server: { middlewareMode: true, watch: null, ws: false }, appType: 'custom' });
  try {
    const { default: Dialog } = await server.ssrLoadModule('/src/records/ConvertLeadDialog.vue');
    const { default: View } = await server.ssrLoadModule('/src/records/RecordView.vue');
    const { i18n } = await server.ssrLoadModule('/src/i18n.ts');
    const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:pathMatch(.*)*', component: {} }] }); await router.push('/');
    async function render(component: any, state: unknown) { const app = createSSRApp({ render: () => h(component, { state }) }); app.use(router).use(i18n); return renderToString(app); }
    const statuses = [{ active: true, defaultValue: false, value: 'Qualified', label: 'Qualified label' }];
    const dialog = (changes: object = {}) => render(Dialog, Object.assign(new ConvertState(), { company: lead.company, name: lead.name, dialogOpen: true, status: 'Qualified', statuses }, changes));
    const existing = { existingAccount: true, accountId: account, accounts: [{ id: account, name: 'First' }], existingContact: true, contactId: contact, contacts: [{ id: contact, name: 'Grace' }] };
    const pattern = (text: string) => text.replaceAll("'", '&#39;').replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
    const field = (html: string, name: string) => new RegExp(`<(?:input|select)[^>]*data-field="${name}"[^>]*>`).exec(html)?.[0] ?? '';
    const disabled = (control: string) => / disabled(?=[ >])/.test(control);
    const read = async (code: string) => JSON.parse(await readFile(new URL(`../../locales/messages/${code}.json`, import.meta.url), 'utf8')) as Record<string, string>;
    const english = await read('en_US');
    const keys = Object.keys(english).filter(key => key.startsWith('convert.') || key === 'a11y.converted');
    assert.ok(keys.includes('convert.title') && keys.includes('a11y.converted'));
    for (const code of ['en_US', 'de', 'fr', 'pt_BR', 'iw']) {
      const messages = await read(code);
      i18n.global.setLocaleMessage(code, { ...messages }); i18n.global.locale.value = code;
      for (const key of keys) assert.ok(messages[key], `${code}: ${key}`);
      const text = (key: string) => pattern(messages[key]!);
      const html = await dialog();
      const id = (attribute: string) => new RegExp(`<dialog[^>]*${attribute}="([^"]+)"`).exec(html)?.[1];
      assert.match(html, new RegExp(`<h2[^>]*id="${id('aria-labelledby')}"[^>]*>${text('convert.title')}</h2>`));
      assert.match(html, new RegExp(`<p[^>]*id="${id('aria-describedby')}"[^>]*>${text('convert.hint')}</p>`));
      for (const key of ['convert.account', 'convert.contact', 'convert.opportunity']) assert.match(html, new RegExp(`<legend[^>]*>${text(key)}</legend>`));
      assert.match(html, new RegExp(`${text('convert.newAccount')}: <bdi[^>]*>Acme</bdi>`));
      assert.match(html, new RegExp(`${text('convert.newContact')}: <bdi[^>]*>Ada Example</bdi>`));
      assert.match(html, /<option[^>]*value="Qualified"[^>]*>\s*Qualified label\s*<\/option>/);
      for (const key of ['convert.existingAccount', 'convert.createOpportunity', 'convert.opportunityName', 'convert.opportunityHint', 'convert.status', 'convert.open', 'action.cancel'])
        assert.match(html, new RegExp(`>\\s*${text(key)}\\s*<`), `${code}: ${key}`);
      assert.doesNotMatch(html, /role="alert"/);
      const chosen = await dialog(existing);
      for (const key of ['convert.accountId', 'convert.contactId']) assert.match(chosen, new RegExp(`>\\s*${text(key)}\\s*<input`), `${code}: ${key}`);
      const contactRadio = (page: string) => new RegExp(`<input[^>]*>\\s*${text('convert.existingContact')}`).exec(page)?.[0] ?? '';
      assert.match(contactRadio(html), /type="radio"/); assert.ok(disabled(contactRadio(html))); assert.ok(!disabled(contactRadio(chosen)));
      for (const name of ['accountId', 'contactId']) {
        assert.equal(field(html, name), '');
        assert.match(field(chosen, name), / required(?=[ >])/); assert.match(field(chosen, name), / dir="ltr"/);
      }
      const denied = await dialog({ error: 'convert.denied' });
      assert.match(denied, new RegExp(`<p[^>]*role="alert"[^>]*>(?:<!--\\[-->)?${text('convert.denied')}`)); assert.doesNotMatch(denied, /convert\.denied/);
      const unknown = await dialog({ error: 'UNKNOWN_EXCEPTION' });
      assert.match(unknown, new RegExp(`<p[^>]*role="alert"[^>]*>(?:<!--\\[-->)?${text('state.error')} <bdi dir="ltr"[^>]*>UNKNOWN_EXCEPTION</bdi>`));
    }
    i18n.global.locale.value = 'en_US';
    const modes: [object, boolean, string, boolean, boolean][] = [
      [{ loading: true }, true, english['state.loading']!, false, true],
      [{ ...existing, saving: true }, true, english['convert.converting']!, false, false],
      [{ status: '', statuses: [] }, false, '', false, true],
      [{}, false, '', true, true],
    ];
    for (const [changes, busy, message, canSend, canEdit] of modes) {
      const html = await dialog(changes), controls = html.match(/<(?:input|select|button)\b[^>]*>/g) ?? [];
      assert.match(html, new RegExp(`<dialog[^>]*aria-busy="${busy}"`)); assert.match(html, new RegExp(`<p role="status"[^>]*>${pattern(message)}</p>`));
      const [first, cancel, send] = [controls[0]!, controls.at(-2)!, controls.at(-1)!];
      // The choices are usable while the statuses load.
      assert.match(first, /type="radio"/); assert.equal(disabled(first), !canEdit);
      assert.match(cancel, /type="button"/); assert.equal(disabled(cancel), !canEdit);
      assert.match(send, /class="p-primary"/); assert.equal(disabled(send), !canSend);
      assert.doesNotMatch(html, /type="submit"/, 'Enter in a field must not convert the lead');
      if (!canEdit) assert.ok(controls.length === 11 && controls.every(disabled), html);
    }
    const named = await dialog(), long = await dialog({ company: 'x'.repeat(121) }), declined = await dialog({ createOpportunity: false });
    assert.match(named, /<h2[^>]* tabindex="-1"/, 'the title can take the focus');
    assert.match(field(named, 'opportunityName'), / maxlength="80"/); assert.doesNotMatch(field(named, 'opportunityName'), / required/);
    const hint = /<fieldset[^>]*aria-describedby="([^"]+)"/.exec(named)?.[1];
    assert.match(named, new RegExp(`<p[^>]*id="${hint}"[^>]*>${pattern(english['convert.opportunityHint']!)}</p>`));
    assert.match(field(long, 'opportunityName'), / required(?=[ >])/); assert.equal(field(declined, 'opportunityName'), '');
    for (const html of [long, declined]) { assert.ok(!html.includes(english['convert.opportunityHint']!)); assert.doesNotMatch(html, /<fieldset[^>]*aria-describedby/); }
    const inputs = ['accountId', 'contactId', 'opportunityName', 'convertedStatus'];
    const refused = await dialog({ ...existing, fieldErrors: Object.fromEntries(inputs.map(name => [name, `BAD_${name}`])) });
    for (const name of inputs) { assert.match(field(refused, name), / aria-invalid="true"/); assert.ok(refused.includes(`>BAD_${name}<`)); }
    for (const choice of ['First', 'Grace']) assert.match(refused, new RegExp(`<datalist[^>]*>(?:(?!</datalist>).)*<option[^>]*>\\s*${choice}\\s*</option>`, 's'));

    const description = { name: 'Lead', updateable: true, deletable: true, fields: [{ name: 'Name', type: 'string', nameField: true }, { name: 'Status', type: 'picklist', picklistValues: [] }] };
    const page = { object: 'Lead', id: lead.id, record: { Name: lead.name, Company: lead.company }, converted: false, canConvert: true, description, sections: [], related: [], stored: [], currency: 'USD', deleting: false, notFound: false };
    const pages: [object, string[]][] = [
      [page, [english['record.edit']!, english['convert.open']!, english['action.delete']!]],
      [{ ...page, converted: true, canConvert: false }, [english['action.delete']!]],
      [{ ...page, canConvert: false, description: { ...description, updateable: false } }, [english['action.delete']!]],
    ];
    for (const [state, actions] of pages) {
      const html = await render(View, state);
      const title = /<div class="p-title">([\s\S]*?)<\/div>/.exec(html)?.[1] ?? '';
      assert.deepEqual([...title.matchAll(/<(a|button)\b[^>]*>([\s\S]*?)<\/\1>/g)].map(action => action[2]!.replace(/<[^>]*>/g, '').trim()), actions);
      assert.equal(html.includes(`/r/Lead/${lead.id}/edit`), actions.length > 1);
      const dialogs = (html.match(/<dialog[\s\S]*?<\/dialog>/g) ?? []).filter(part => new RegExp(`<h2[^>]*>${pattern(english['convert.title']!)}</h2>`).test(part));
      assert.equal(dialogs.length, actions.length > 1 ? 1 : 0); assert.doesNotMatch(html, /role="alert"/);
    }

    // What the page does with each outcome. The tests have no DOM, so the rendered component's own script runs against stand-ins.
    const { actionAnnouncement } = await server.ssrLoadModule('/src/app/announcements.ts');
    let view: any;
    const probed = { ...View, setup: (props: unknown, context: unknown) => view = View.setup(props, context) };
    for (const [outcome, expected] of [
      [{ account, converted: true, error: '' }, ['close', 'announce a11y.converted', `open /r/Account/${account}`]],
      [{ account: '', converted: true, error: '' }, ['close', 'announce a11y.converted', 'refresh', 'focus heading']],
      [{ account: '', converted: true, error: 'convert.already' }, ['close', 'refresh', 'focus heading']],
      [{ account: '', converted: false, error: 'convert.denied' }, ['focus error']],
    ] as const) {
      const steps: string[] = [];
      await render(probed, { ...page, refresh: async () => { steps.push('refresh'); } });
      const stop = watch(actionAnnouncement, key => { if (key) steps.push(`announce ${key}`); }, { flush: 'sync' });
      router.push = async to => { steps.push(`open ${String(to)}`); };
      view.convertDialog.value = { close: () => steps.push('close'), focusError: async () => { steps.push('focus error'); } };
      view.heading.value = { focus: () => steps.push('focus heading') };
      view.convert.submit = async () => { Object.assign(view.convert, { converted: outcome.converted, error: outcome.error }); return outcome.account; };
      await view.convertLead(); stop();
      assert.deepEqual(steps, expected, JSON.stringify(outcome));
    }
  } finally { await server.close(); }
});
