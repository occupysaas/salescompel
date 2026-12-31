// Setup → Outbound messages, mounted against a fake request seam (no network) with the real English texts: the two
// tables, their states, Retry and Delete, the switch and the detail. What needs no renderer is in
// outbound-messages-api.test.ts.
import test from 'node:test';
import assert from 'node:assert/strict';
import {
  alerts, button, cells, click, delivery, endpoint, flip, flush, id, marked, message, mountAt, openDialog, page, switches, when, words,
} from './support/outbound-messages-mount.ts';
import type { FakeElement } from './support/sfc-renderer.ts';

const list = 'GET candidate/outboundMessages', one = `${list}/${id}`, waiting = 'GET candidate/outboundDeliveries?state=waiting', failed = 'GET candidate/outboundDeliveries?state=failed';
const texts = (row: FakeElement) => row.find('button').map(words);
const deferred = () => { let resolve!: (value?: unknown) => void; const promise = new Promise<unknown>(r => { resolve = r; }); return { promise, resolve }; };

test('the messages show where they go, as whom, whether they can be sent, their counts and their switch', async ctx => {
  const other = '04k000000000002AAA';
  const m = await mountAt(ctx, 'OutboundMessages', [page], {
    messages: [message(), message({ id: other, object: 'Account', name: 'Sync', endpoint: '', user: '', runs: false, sending: true })],
    deliveries: [delivery('a'), delivery('b', { state: 'sending' }), delivery('c', { state: 'failed' })],
  });
  assert.deepEqual(m.seen(), [list, waiting]);
  const rows = marked(m.root, 'data-message');
  assert.deepEqual(rows.map(cells), [
    ['Notify', 'Lead', endpoint, 'sender@example.com', 'Yes', '2', '1', 'Send Lead.Notify'],
    ['Sync', 'Account', '', '', 'No', '0', '0', 'Send Account.Sync'],
  ]);
  assert.deepEqual(switches(m.root).map(s => s.props.checked), [false, true]);
  for (const s of switches(m.root)) assert.equal(m.root.findAll(el => el.tag === 'label' && el.props.for === s.props.id).length, 1, 'each switch has its label');
  await click(m.link('Notify'));
  assert.equal(m.path(), `${page}/${id}`);
});

test('the page shows a spinner while it loads, then that there is nothing', async ctx => {
  const hold = deferred();
  const m = await mountAt(ctx, 'OutboundMessages', [page], { messages: [], refuse: call => call === list ? hold.promise : undefined });
  const section = m.root.find('section')[0]!;
  assert.equal(section.props['aria-busy'], true);
  assert.deepEqual(section.findAll(el => el.props.role === 'status').map(el => el.props['aria-label']), ['Loading…']);
  hold.resolve(); await flush();
  assert.equal(section.props['aria-busy'], false);
  assert.deepEqual(section.findAll(el => el.props.role === 'status').map(words), ['No outbound messages have been deployed yet.']);
  assert.ok(m.root.findAll(el => el.props.role === 'status').map(words).includes('No deliveries are waiting.'));
  await click(marked(m.root, 'data-view', 'failed')[0]!);
  assert.ok(m.root.findAll(el => el.props.role === 'status').map(words).includes('No deliveries have failed.'));
});

test('a failed load of either table says so and offers a retry', async ctx => {
  let refuse = true;
  const m = await mountAt(ctx, 'OutboundMessages', [page], { deliveries: [delivery('a')], refuse: (_, ApiError) => refuse ? new ApiError(403, 'INSUFFICIENT_ACCESS') : undefined });
  const noAccess = 'You need the Modify All Data permission to manage outbound messages.';
  assert.equal(alerts(m.root).length, 2);
  for (const alert of alerts(m.root)) assert.ok(alert.startsWith(noAccess), alert);
  assert.deepEqual([marked(m.root, 'data-message').length, marked(m.root, 'data-delivery').length], [0, 0]);
  refuse = false;
  for (const retry of m.root.find('button').filter(b => words(b) === 'Try again')) await click(retry);
  assert.deepEqual(alerts(m.root), []);
  assert.deepEqual([marked(m.root, 'data-message').length, marked(m.root, 'data-delivery').length], [1, 1]);
});

test('waiting deliveries show the next attempt and the expiry, failed ones when they failed; one being sent has no actions', async ctx => {
  const m = await mountAt(ctx, 'OutboundMessages', [page], { messages: [message({ sending: true })], deliveries: [
    delivery('a', { lastError: 'status', lastStatus: 503 }), delivery('b', { state: 'sending' }), delivery('c'), delivery('d', { state: 'failed' }),
  ] });
  const rows = () => marked(m.root, 'data-delivery');
  const record = '00Q000000000001AAA', due = when('2026-12-30T10:00:00Z'), expiry = when('2026-12-31T08:00:00Z');
  assert.deepEqual(rows().map(r => cells(r).slice(0, 8)), [
    ['Lead.Notify', record, 'Waiting', '2', due, expiry, 'The endpoint answered with an HTTP status other than 200', '503'],
    ['Lead.Notify', record, 'Being sent', '2', '', expiry, '', ''],
    ['Lead.Notify', record, 'Waiting', '2', due, expiry, '', ''],
  ]);
  assert.deepEqual(rows().map(texts), [['Retry', 'Delete'], [], ['Retry', 'Delete']]);
  assert.match(rows()[0]!.find('a')[0]!.props.href, /\/r\/Lead\/00Q000000000001AAA$/);
  const pressed = () => marked(m.root, 'data-view').map(b => b.props['aria-pressed']);
  assert.deepEqual(pressed(), [true, false]);
  m.seen();
  await click(marked(m.root, 'data-view', 'failed')[0]!);
  assert.deepEqual([m.seen(), pressed()], [[failed], [false, true]]);
  assert.deepEqual(rows().map(r => cells(r).slice(0, 7)), [['Lead.Notify', record, 'Failed', '2', when('2026-12-30T09:00:00Z'),
    'Expired without an attempt that got an error, for example while its message was off', '']]);
  assert.deepEqual(rows().map(texts), [['Retry', 'Delete']]);
});

test('Show more asks for the page after the cursor and adds its rows', async ctx => {
  const m = await mountAt(ctx, 'OutboundMessages', [page], {
    pages: (_, before) => before ? { items: [delivery('c')], next: '' } : { items: [delivery('a'), delivery('b')], next: 'x+1=' } });
  m.seen();
  await click(button(m.root, 'Show more'));
  assert.deepEqual(m.seen(), [`${waiting}&before=x%2B1%3D`]);
  assert.deepEqual(marked(m.root, 'data-delivery').map(r => r.props['data-delivery']), ['a', 'b', 'c']);
  assert.equal(button(m.root, 'Show more'), undefined, 'the last page has no cursor');
});

test('a page that comes back empty takes Show more away and gives the focus to the heading', async ctx => {
  const m = await mountAt(ctx, 'OutboundMessages', [page], { pages: (_, before) => before ? { items: [], next: '' } : { items: [delivery('a')], next: 'x' } });
  // Nothing else in the section can take the focus: the fake's selectors would find its first element for an error's Retry.
  marked(m.root, 'data-load-more')[0]!.closest('section')!.querySelector = () => null;
  await click(button(m.root, 'Show more'));
  assert.deepEqual([marked(m.root, 'data-delivery').length, button(m.root, 'Show more')], [1, undefined]);
  assert.equal(words(m.focused()!), 'Deliveries');
});

test('a delivery of a message that is off waits for the switch and names no next attempt, also after a Retry', async ctx => {
  const m = await mountAt(ctx, 'OutboundMessages', [page], { deliveries: [delivery('a'), delivery('b', { messageId: 'unlisted' })] });
  const next = () => marked(m.root, 'data-delivery').map(r => cells(r)[4]);
  const due = when('2026-12-30T10:00:00Z');
  assert.deepEqual(next(), ['When the message is turned on', due], 'nothing is known about a message that isn’t listed');
  await click(button(marked(m.root, 'data-delivery')[0]!, 'Retry'));
  assert.deepEqual(next(), ['When the message is turned on', due]);
  await flip(switches(m.root)[0]!, true);
  await click(button(openDialog(m.root, 'Turn on outbound message')!, 'Turn on'));
  assert.deepEqual(next(), [due, due]);
});

test('Retry sends at once and reloads the deliveries and the counts', async ctx => {
  const m = await mountAt(ctx, 'OutboundMessages', [page], { deliveries: [delivery('a/1', { state: 'failed' }), delivery('b', { state: 'failed' })] });
  await click(marked(m.root, 'data-view', 'failed')[0]!);
  const counts = () => cells(marked(m.root, 'data-message')[0]!).slice(5, 7);
  assert.deepEqual(counts(), ['0', '2']);
  m.seen();
  const retry = button(marked(m.root, 'data-delivery')[0]!, 'Retry');
  assert.equal(retry.props['aria-label'].replace(/[\u2068\u2069]/g, ''), 'Retry the delivery of Lead.Notify for 00Q000000000001AAA');
  await click(retry);
  assert.deepEqual(m.seen(), ['POST candidate/outboundDeliveries/a%2F1/retry', list, failed]);
  assert.deepEqual(marked(m.root, 'data-delivery').map(r => r.props['data-delivery']), ['b']);
  assert.deepEqual(counts(), ['1', '1']);
  assert.equal(words(m.focused()!), 'Deliveries', 'the row is gone, so the heading gets the focus');
});

test('Delete asks first, then reloads the deliveries and the counts', async ctx => {
  const m = await mountAt(ctx, 'OutboundMessages', [page], { deliveries: [delivery('a'), delivery('b')] });
  m.seen();
  const ask = () => click(button(marked(m.root, 'data-delivery')[0]!, 'Delete'));
  await ask();
  const confirm = openDialog(m.root, 'Delete delivery')!;
  assert.ok(words(confirm).includes('Delete the delivery of Lead.Notify for 00Q000000000001AAA?'));
  assert.equal(m.focused(), button(confirm, 'Cancel'), 'the safe choice has focus');
  await click(button(confirm, 'Cancel'));
  assert.deepEqual([confirm.open, m.seen()], [false, []]);
  await ask();
  await click(button(confirm, 'Delete'));
  assert.deepEqual([confirm.open, m.seen()], [false, ['DELETE candidate/outboundDeliveries/a', list, waiting]]);
  assert.deepEqual(marked(m.root, 'data-delivery').map(r => r.props['data-delivery']), ['b']);
  assert.equal(cells(marked(m.root, 'data-message')[0]!)[5], '1');
});

test('after a Delete the row is gone, so the focus goes to the page’s heading and not to its button', async ctx => {
  const slow = deferred(); // The row goes at once, not with the reload.
  let reload = false;
  const m = await mountAt(ctx, 'OutboundMessages', [page], { deliveries: [delivery('a')], refuse: call => reload && call === waiting ? slow.promise : undefined });
  const heading = m.root.find('h1')[0]!, opener = button(marked(m.root, 'data-delivery')[0]!, 'Delete');
  Object.defineProperty(opener, 'isConnected', { get: () => m.root.findAll(el => el === opener).length > 0 });
  (globalThis as any).document.querySelector = (selector: string) => selector === 'main h1' ? heading : null;
  opener.focus();
  await click(opener);
  reload = true;
  await click(button(openDialog(m.root, 'Delete delivery')!, 'Delete'));
  assert.ok(m.focused() === heading);
  slow.resolve(); await flush();
});

test('a Retry of a delivery that is being sent says so and reloads; another failure only shows', async ctx => {
  let code = 500;
  const m = await mountAt(ctx, 'OutboundMessages', [page], { deliveries: [delivery('a')],
    refuse: (call, ApiError) => call.startsWith('POST') ? new ApiError(code, code === 409 ? 'CONFLICT' : 'REQUEST_FAILED') : undefined });
  m.seen();
  const retry = async () => { await click(button(marked(m.root, 'data-delivery')[0]!, 'Retry')); return m.seen(); };
  assert.deepEqual(await retry(), ['POST candidate/outboundDeliveries/a/retry']);
  assert.equal(alerts(m.root).length, 1);
  code = 409; m.deliveries[0]!.state = 'sending';
  assert.deepEqual(await retry(), ['POST candidate/outboundDeliveries/a/retry', list, waiting]);
  assert.deepEqual(alerts(m.root), ['This delivery is being sent. Try again when that has ended.']);
  assert.deepEqual(marked(m.root, 'data-delivery').map(texts), [[]], 'the reloaded row has no actions');
});

test('a Delete of a delivery that is gone says so in the dialog and reloads', async ctx => {
  const m = await mountAt(ctx, 'OutboundMessages', [page], { deliveries: [delivery('a')] });
  await click(button(marked(m.root, 'data-delivery')[0]!, 'Delete'));
  m.deliveries.length = 0; m.seen();
  const confirm = openDialog(m.root, 'Delete delivery')!;
  await click(button(confirm, 'Delete'));
  assert.deepEqual([confirm.open, alerts(confirm)], [true, ['This delivery no longer exists. It was sent or deleted in the meantime.']]);
  assert.deepEqual(m.seen(), ['DELETE candidate/outboundDeliveries/a', list, waiting]);
  assert.equal(marked(m.root, 'data-delivery').length, 0);
});

test('turning on asks first, with what the server has now; Cancel sends nothing, Turn on sends the switch', async ctx => {
  let hold: ReturnType<typeof deferred> | undefined;
  const m = await mountAt(ctx, 'OutboundMessages', [page], { deliveries: [delivery('a')], refuse: call => call === one ? hold?.promise : undefined });
  const box = switches(m.root)[0]!;
  // Queued after the page was loaded.
  m.deliveries.push(delivery('b'), delivery('c'), delivery('d', { state: 'failed' }));
  m.seen();
  hold = deferred();
  assert.equal(await flip(box, true), false, 'the box shows the stored state');
  const dialog = openDialog(m.root, 'Turn on outbound message Lead.Notify')!;
  assert.deepEqual([m.seen(), button(dialog, 'Turn on').props.disabled], [[one], true], 'nothing to confirm before the message has loaded');
  assert.equal(m.focused(), button(dialog, 'Cancel'), 'the safe choice has focus');
  hold.resolve(); await flush();
  assert.equal(button(dialog, 'Turn on').props.disabled, false);
  assert.match(words(dialog), /This starts calls to an outside system/);
  const fact = (name: string) => words(marked(dialog, 'data-fact', name)[0]!);
  assert.deepEqual([fact('endpoint'), fact('fields'), fact('user')], [endpoint, 'Id, Company, LastName', 'sender@example.com']);
  assert.equal(words(marked(dialog, 'data-waiting')[0]!),
    '3 deliveries are waiting. They go to the present endpoint, with the present fields and as the present user, whatever these were when they were queued.');
  assert.equal(marked(dialog, 'data-cannot-send').length, 0);
  await click(button(dialog, 'Cancel'));
  assert.deepEqual([dialog.open, m.writes(), switches(m.root)[0]!.props.checked], [false, [], false]);
  await flip(box, true);
  await click(button(dialog, 'Turn on'));
  assert.deepEqual(m.writes(), [{ call: `PATCH candidate/outboundMessages/${id}`, body: { sending: true } }]);
  assert.deepEqual([dialog.open, switches(m.root)[0]!.props.checked], [false, true]);
});

test('Cancel while the question loads leaves a late answer without effect on the next question', async ctx => {
  const other = '04k000000000002AAA', slow = deferred();
  const m = await mountAt(ctx, 'OutboundMessages', [page], { messages: [message(), message({ id: other, name: 'Sync', user: 'other@example.com' })],
    refuse: call => call === one ? slow.promise : undefined });
  await flip(switches(m.root)[0]!, true);
  const dialog = openDialog(m.root, 'Turn on outbound message Lead.Notify')!;
  await click(button(dialog, 'Cancel'));
  assert.equal(dialog.open, false);
  await flip(switches(m.root)[1]!, true);
  slow.resolve(); await flush();
  assert.equal(words(marked(openDialog(m.root, 'Turn on outbound message Lead.Sync')!, 'data-fact', 'user')[0]!), 'other@example.com');
  assert.deepEqual(m.writes(), []);
});

test('the question about a message that is gone says so, offers nothing to try and reloads the messages and the deliveries', async ctx => {
  let gone = false;
  const m = await mountAt(ctx, 'OutboundMessages', [page], { deliveries: [delivery('a')], refuse: (call, ApiError) => gone && call.startsWith('PATCH') ? new ApiError(404, 'NOT_FOUND') : undefined });
  const text = 'This outbound message no longer exists. It was deleted in the meantime.';
  await flip(switches(m.root)[0]!, true);
  const dialog = openDialog(m.root, 'Turn on outbound message')!;
  // Deleted after the question had loaded.
  gone = true; m.messages.length = 0; m.deliveries.length = 0; m.seen();
  await click(button(dialog, 'Turn on'));
  assert.deepEqual([dialog.open, alerts(dialog), marked(dialog, 'data-fact').length], [true, [text], 0]);
  assert.deepEqual([button(dialog, 'Try again'), button(dialog, 'Turn on').props.disabled], [undefined, true]);
  assert.deepEqual(m.seen(), [`PATCH candidate/outboundMessages/${id}`, list, waiting]);
  assert.deepEqual([marked(m.root, 'data-message').length, marked(m.root, 'data-delivery').length], [0, 0]);
});

test('a message that is gone before the question loads, or when it is turned off, is taken out of the list with its deliveries', async ctx => {
  const other = '04k000000000002AAA';
  const m = await mountAt(ctx, 'OutboundMessages', [page], { messages: [message(), message({ id: other, name: 'Sync', sending: true })],
    deliveries: [delivery('a'), delivery('b', { messageId: other, message: 'Sync' })] });
  const rows = () => marked(m.root, 'data-delivery').map(r => r.props['data-delivery']);
  const [first, second] = switches(m.root);
  m.messages.shift(); m.deliveries.shift();
  await flip(first!, true);
  const dialog = openDialog(m.root, 'Turn on outbound message')!;
  assert.deepEqual([alerts(dialog).length, button(dialog, 'Try again')], [1, undefined]);
  await click(button(dialog, 'Cancel'));
  assert.deepEqual(marked(m.root, 'data-message').map(r => cells(r)[0]), ['Sync']);
  assert.deepEqual(rows(), ['b']);
  m.messages.length = 0; m.deliveries.length = 0;
  await flip(second!, false);
  assert.deepEqual([alerts(m.root.find('section')[0]!), marked(m.root, 'data-message').length], [['This outbound message no longer exists. It was deleted in the meantime.'], 0]);
  assert.deepEqual(rows(), []);
});

test('a message that can’t be sent can be turned on, and the question says what happens to the deliveries that wait', async ctx => {
  const m = await mountAt(ctx, 'OutboundMessages', [page], { messages: [message({ runs: false })], deliveries: [delivery('a'), delivery('b')] });
  await flip(switches(m.root)[0]!, true);
  const dialog = openDialog(m.root, 'Turn on outbound message')!;
  assert.match(words(marked(dialog, 'data-cannot-send')[0]!), /nothing goes out until it can be sent/);
  assert.equal(words(marked(dialog, 'data-waiting')[0]!), 'Waiting deliveries: 2. Once the message is turned on, each of their attempts fails until it can be sent.');
});

test('a message that can’t be sent can be turned on, and the question says that nothing goes out', async ctx => {
  const m = await mountAt(ctx, 'OutboundMessages', [page], { messages: [message({ runs: false })] });
  await flip(switches(m.root)[0]!, true);
  const dialog = openDialog(m.root, 'Turn on outbound message')!;
  assert.match(words(marked(dialog, 'data-cannot-send')[0]!), /nothing goes out until it can be sent/);
  assert.equal(marked(dialog, 'data-waiting').length, 0, 'nothing waits');
  await click(button(dialog, 'Turn on'));
  assert.equal(switches(m.root)[0]!.props.checked, true);
});

test('when the message fails to load there is nothing to confirm until a retry; a refused change keeps the question and the stored state', async ctx => {
  let refuse = true;
  const m = await mountAt(ctx, 'OutboundMessages', [page], { refuse: (call, ApiError) => refuse && (call === one || call.startsWith('PATCH')) ? new ApiError(500, 'REQUEST_FAILED') : undefined });
  await flip(switches(m.root)[0]!, true);
  const dialog = openDialog(m.root, 'Turn on outbound message')!;
  assert.deepEqual(alerts(dialog), ['The request failed. Please try again.Try again']);
  assert.equal(button(dialog, 'Turn on').props.disabled, true);
  refuse = false;
  await click(button(dialog, 'Try again'));
  assert.deepEqual([alerts(dialog), button(dialog, 'Turn on').props.disabled], [[], false]);
  refuse = true;
  await click(button(dialog, 'Turn on'));
  assert.deepEqual([dialog.open, switches(m.root)[0]!.props.checked], [true, false]);
  assert.deepEqual(alerts(dialog), ['The request failed. Please try again.']);
  assert.ok(!alerts(dialog).join().includes('listener.example.com'));
});

test('turning off is done at once; a refusal shows and the switch stays on', async ctx => {
  let refuse = true;
  const m = await mountAt(ctx, 'OutboundMessages', [page], { messages: [message({ sending: true })],
    refuse: (call, ApiError) => refuse && call.startsWith('PATCH') ? new ApiError(500, 'REQUEST_FAILED') : undefined });
  m.seen();
  assert.equal(await flip(switches(m.root)[0]!, false), true, 'the box shows the stored state until the server has answered');
  assert.equal(m.root.find('dialog').some(d => d.open), false, 'no question');
  assert.deepEqual([alerts(m.root).length, switches(m.root)[0]!.props.checked], [1, true]);
  assert.deepEqual(m.seen(), [`PATCH candidate/outboundMessages/${id}`]);
  refuse = false;
  await flip(switches(m.root)[0]!, false);
  assert.deepEqual(m.writes(), [{ call: `PATCH candidate/outboundMessages/${id}`, body: { sending: false } }]);
  assert.deepEqual([alerts(m.root), switches(m.root)[0]!.props.checked], [[], false]);
});

test('closing the detail reloads the messages and the deliveries', async ctx => {
  const m = await mountAt(ctx, 'OutboundMessages', [page]);
  await m.router.push(`${page}/${id}`); await flush();
  m.seen();
  await m.router.push(page); await flush();
  assert.deepEqual(m.seen().sort(), [list, waiting].sort());
});

test('the detail shows the definition, why the message can’t be sent and what uses it, and has no WSDL then', async ctx => {
  const m = await mountAt(ctx, 'OutboundMessageDetail', [page, `${page}/${id}`], { messages: [message({ runs: false, useDeadLetterQueue: true,
    problems: [{ code: 'outbound-incomplete', message: 'The field Gone__c does not exist' }, { code: 'outbound-field-unsupported', message: 'The field Address can’t be sent' }, { code: 'new-code', message: 'Another reason' }],
    rules: [{ id: '01Q1/a', name: 'Escalate', active: true }, { id: '01Q2', name: 'Old', active: false }],
    flows: [{ name: 'Lead_Notify', version: 3, active: true, waiting: false }, { name: 'Lead_Notify', version: 2, active: false, waiting: true }] })] });
  assert.deepEqual(m.seen(), [one]);
  const dialog = openDialog(m.root, 'Outbound message Notify')!;
  assert.equal(dialog.props.class, 'sc-modal full');
  assert.deepEqual(Object.fromEntries(marked(dialog, 'data-fact').map(f => [f.props['data-fact'], words(f)])), {
    label: 'Notify the listener', description: 'Tells the listener', object: 'Lead', endpoint, user: 'sender@example.com', apiVersion: '65.0',
    fields: 'Id, Company, LastName', sessionId: 'Yes — stored only: a session ID is never sent',
    keepFailures: 'Yes — stored without effect: failed deliveries of every message are listed for 7 days', protected: 'No',
  });
  const items = (name: string) => marked(dialog, name)[0]!.find('li').map(words);
  const targets = (name: string) => marked(dialog, name)[0]!.find('a').map(a => a.props.href.slice(a.props.href.indexOf('/setup/')));
  assert.deepEqual(items('data-problems'), ['Outbound message is incomplete — The field Gone__c does not exist',
    'Outbound message has a field that can’t be sent — The field Address can’t be sent', 'new-code — Another reason']);
  assert.deepEqual(items('data-rules'), ['Escalate — active', 'Old — not active']);
  assert.deepEqual(targets('data-rules'), ['/setup/workflow-rules/01Q1%2Fa', '/setup/workflow-rules/01Q2']);
  assert.deepEqual(items('data-flows'), ['Lead_Notify — version 3, active', 'Lead_Notify — version 2, not active, has scheduled work waiting']);
  assert.deepEqual(targets('data-flows'), ['/setup/flows/Lead_Notify', '/setup/flows/Lead_Notify']);
  const download = marked(dialog, 'data-download')[0]!;
  assert.equal(download.props.disabled, true);
  assert.equal(words(dialog.findAll(el => el.props.id === download.props['aria-describedby'])[0]!), 'There is no WSDL while the message can’t be sent.');
  await click(button(dialog, 'Close'));
  assert.equal(m.path(), page);
});

test('the detail of a message in order says so, names no users, and shows a refused download', async ctx => {
  const m = await mountAt(ctx, 'OutboundMessageDetail', [page, `${page}/${id}`], { refuse: (call, ApiError) => call.endsWith('/wsdl') ? new ApiError(409, 'REQUEST_FAILED') : undefined });
  const dialog = openDialog(m.root, 'Outbound message Notify')!;
  for (const text of ['This message can be sent.', 'No workflow rule uses it.', 'No active flow uses it.']) assert.ok(words(dialog).includes(text), text);
  const download = marked(dialog, 'data-download')[0]!;
  assert.equal(download.props.disabled, false);
  m.seen();
  await click(download);
  assert.deepEqual([m.seen(), alerts(dialog)], [[`${one}/wsdl`], ['There is no WSDL while the message can’t be sent.']]);
});

test('Download saves the WSDL under the message’s name; one that comes after the message is gone saves nothing', async ctx => {
  let hold: ReturnType<typeof deferred> | undefined;
  const m = await mountAt(ctx, 'OutboundMessageDetail', [page, `${page}/${id}`], { messages: [message({ sending: true })], refuse: call => call.endsWith('/wsdl') ? hold?.promise : undefined });
  const saved: string[] = [], document = (globalThis as any).document;
  document.body = { append() {} };
  document.createElement = () => ({ download: '', click() { saved.push(this.download); }, remove() {} });
  ctx.mock.timers.enable({ apis: ['setTimeout'] }); // The address of the file is given back later.
  const dialog = openDialog(m.root, 'Outbound message Notify')!, download = marked(dialog, 'data-download')[0]!;
  await click(download);
  assert.deepEqual([saved, alerts(dialog)], [['Notify.wsdl'], []]);
  hold = deferred();
  const late = click(download);
  m.messages.length = 0;
  await flip(switches(m.root)[0]!, false);
  assert.ok(openDialog(m.root, 'Page not found'), 'the switch finds the message gone');
  m.messages.push(message()); // The file was made before the message went.
  hold.resolve(); await late;
  ctx.mock.timers.reset();
  assert.deepEqual([saved, alerts(m.root)], [['Notify.wsdl'], []]);
});

test('the switch of the detail asks before it turns on and turns off at once', async ctx => {
  const m = await mountAt(ctx, 'OutboundMessageDetail', [page, `${page}/${id}`]);
  assert.equal(await flip(switches(m.root)[0]!, true), false);
  assert.deepEqual(m.writes(), []);
  await click(button(openDialog(m.root, 'Turn on outbound message')!, 'Turn on'));
  assert.equal(switches(m.root)[0]!.props.checked, true);
  await flip(switches(m.root)[0]!, false);
  assert.deepEqual(m.writes().map(c => c.body), [{ sending: true }, { sending: false }]);
  assert.equal(switches(m.root)[0]!.props.checked, false);
});

test('an address naming no message shows Page not found over the page', async ctx => {
  const m = await mountAt(ctx, 'OutboundMessageDetail', [page, `${page}/04k000000000009AAA`]);
  await click(button(openDialog(m.root, 'Page not found')!, 'Close'));
  assert.equal(m.path(), page);
});
