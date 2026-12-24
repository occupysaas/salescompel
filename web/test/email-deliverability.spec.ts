import { expect, type APIRequestContext } from '@playwright/test';
import { api as requestApi, tenantAdmin, messagesFor, signIn, test } from './helpers/app-session';
import { withReportCleanup } from '../../compat/clients/node/src/candidate-reports-assertions.ts';
import { deployZip, destructiveZip, wrap } from '../../compat/clients/node/src/metadata-zip.ts';
import { sinkHeader, waitForSinkMessages } from '../../compat/clients/node/src/smtp-sink-messages.ts';
import { chooseLanguage } from './helpers/header';

// Plan 80: in Setup, lower the email access level to system and raise it again; on a Contact whose address
// bounced, see the warning and confirm the address; choose two Contacts in a list, send them a template as a list
// email and see both as sent.
test.describe.configure({ mode: 'serial' });

// Deploys over the REST endpoint and waits for the result, as email-template.spec.ts does.
async function deployTemplate(request: APIRequestContext, zip: Buffer, token: string) {
  const headers = { Authorization: `Bearer ${token}` };
  const base = `${process.env.CANDIDATE_URL}/services/data/v65.0/metadata/deployRequest`;
  const started = await request.post(base, { headers, multipart: {
    entity_content: { name: 'entity_content', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify({ deployOptions: { singlePackage: true, rollbackOnError: true } })) },
    file: { name: 'package.zip', mimeType: 'application/zip', buffer: zip },
  } });
  expect(started.status()).toBe(201);
  const { id } = await started.json();
  await expect.poll(async () => (await (await request.get(`${base}/${id}?includeDetails=true`, { headers })).json()).deployResult.done, { timeout: 60000 }).toBe(true);
  const { deployResult } = await (await request.get(`${base}/${id}?includeDetails=true`, { headers })).json();
  expect(deployResult.success, JSON.stringify(deployResult.details?.componentFailures)).toBe(true);
}



for (const locale of ['en_US', 'iw']) test(`email deliverability journey ${locale}`, async ({ page, request }) => {
  // Two metadata deploys (up to 60 s each), list mail that the mail worker sends in the background and the page
  // journeys: a deadline only a hang reaches.
  test.setTimeout(420_000);
  // A lower access level permanently fails queued mail, so isolate this entire journey.
  const { admin, token } = tenantAdmin('email');
  const api = (client: APIRequestContext, path: string, method = 'GET', data?: unknown) =>
    requestApi(client, path, method, data, token);
  const deploy = (client: APIRequestContext, zip: Buffer) => deployTemplate(client, zip, token);
  const level = async (client: APIRequestContext) => (await api(client, 'candidate/emailDeliverability')).accessLevel;
  const sink = process.env.SALESCOMPEL_ACCEPTANCE_SMTP_DIR!;
  expect(sink, 'the run sets the SMTP sink directory').toBeTruthy();
  const text = messagesFor(locale);
  const suffix = process.env.CANDIDATE_RUN_ID!.replace(/[^A-Za-z0-9]/g, '').slice(-12);
  const run = `${locale.replace(/_/g, '')}${suffix}`;
  const folder = `P80Web_${run}`;
  const template = `P80WebText_${run}`;
  const label = `P80 Web ${run}`;
  const prefix = `P80 list ${run}`;
  const people = ['Ada', 'Grace'].map(name => ({
    lastName: `${prefix} ${name}`,
    email: `p80-web-${run.toLowerCase()}-${name.toLowerCase()}@example.com`,
    id: '',
  }));
  const subjectOf = (lastName: string) => `P80 web note for ${lastName}`;
  const bounced = { lastName: `P80 bounce ${run}`, email: `p80-web-${run.toLowerCase()}-bounce@example.com`, id: '' };
  let view = '';
  let deployed = false;

  const cleanup = async () => {
    const subjects = people.map(p => `'${subjectOf(p.lastName)}'`).join(', ');
    const found = await api(request, 'query?q=' + encodeURIComponent(`SELECT Id FROM EmailMessage WHERE Subject IN (${subjects})`));
    for (const { Id } of found.records as { Id: string }[]) await api(request, 'sobjects/EmailMessage/' + Id, 'DELETE');
    for (const p of [...people, bounced]) if (p.id) await api(request, 'sobjects/Contact/' + p.id, 'DELETE');
    if (view) await api(request, `candidate/sobjects/Contact/listviews/${view}`, 'DELETE');
    if (deployed) {
      await deploy(request, destructiveZip({ EmailTemplate: [`${folder}/${template}`] }));
      await deploy(request, destructiveZip({ EmailTemplate: [folder] }));
    }
  };

  await withReportCleanup(async () => {
    expect(await level(request), 'the run starts at all').toBe('all');
    deployed = true;
    await deploy(request, deployZip({ EmailTemplate: [folder, `${folder}/${template}`] }, {
      [`email/${folder}-meta.xml`]: wrap('EmailFolder', `<accessType>Public</accessType><name>${label}</name>`),
      [`email/${folder}/${template}.email`]: 'Hello {!Contact.LastName}, this list email comes from the browser journey.\n',
      [`email/${folder}/${template}.email-meta.xml`]: wrap('EmailTemplate',
        `<available>true</available><encodingKey>UTF-8</encodingKey><name>${label}</name><subject>P80 web note for {!Contact.LastName}</subject><type>text</type><uiType>Aloha</uiType>`),
    }));
    for (const p of [...people, bounced]) {
      ({ id: p.id } = await api(request, 'sobjects/Contact', 'POST', { LastName: p.lastName, Email: p.email, OwnerId: admin.id }));
    }
    // A bounce as the server would mark it (D80-11), set through the API.
    await api(request, 'sobjects/Contact/' + bounced.id, 'PATCH', { EmailBouncedDate: '2026-12-01T10:00:00Z', EmailBouncedReason: '550 5.1.1 no such user here' });
    // A view of just this journey's two Contacts. The API token's user creates it and the browser signs in as
    // admin, another user, who sees a Private view only of their own (listviews.List), so it is for Everyone.
    ({ id: view } = await api(request, 'candidate/sobjects/Contact/listviews', 'POST', {
      developerName: `P80Web_${run}`, label: prefix, visibility: 'Everyone', filterScope: 'Everything',
      filters: [{ field: 'LastName', operation: 'startsWith', value: prefix }],
      columns: ['LastName', 'Email'], sortField: 'LastName', sortDirection: 'ASC',
    }));

    // Setup → Email access: lower the level to system, then raise it to all again (D80-06).
    // Sign-in returns only to the routes session_http.go allows (no setup page), so open the page after it.
    await signIn(page, admin);
    await page.goto('/#/setup/email-deliverability');
    await expect(page).toHaveURL(/#\/setup\/email-deliverability$/);
    // The heading is still in the default language here; the locale is chosen next.
    await expect(page.locator('main h1')).toBeVisible();
    await chooseLanguage(page, locale);
    await expect(page.locator('html')).toHaveAttribute('dir', locale === 'iw' ? 'rtl' : 'ltr');
    const current = page.locator('[data-current] strong');
    await expect(current).toHaveText(text['setup.emailDeliverability.level.all']);
    await expect(page.locator('[data-mailbox]')).toHaveText(text['setup.emailDeliverability.mailboxOn']);
    const choose = async (to: 'system' | 'all') => {
      await page.getByRole('button', { name: text['setup.emailDeliverability.change'], exact: true }).click();
      const dialog = page.getByRole('dialog', { name: text['setup.emailDeliverability.editTitle'] });
      await expect(dialog).toBeVisible();
      await dialog.getByRole('radio', { name: text[`setup.emailDeliverability.level.${to}`], exact: true }).check();
      // Lowering says that waiting mail won't be sent; raising says nothing.
      await expect(dialog.locator('[data-lower]')).toHaveText(to === 'system' ? text['setup.emailDeliverability.lowerWarning']! : '');
      await dialog.getByRole('button', { name: text['action.save'], exact: true }).click();
      await expect(dialog).toBeHidden();
      await expect(current).toHaveText(text[`setup.emailDeliverability.level.${to}`]);
      expect(await level(request)).toBe(to);
    };
    await choose('system');
    await choose('all');

    // A Contact whose address bounced: the warning stops Send until the address is confirmed (D80-12).
    await page.goto('/#/r/Contact/' + bounced.id);
    await expect(page.locator('main h1')).toBeVisible();
    const open = page.locator('section', { has: page.getByRole('heading', { name: text['activity.open'], exact: true }) });
    await open.getByRole('button', { name: text['activity.email'], exact: true }).click();
    const compose = page.getByRole('dialog', { name: text['email.title'] });
    await expect(compose).toBeVisible();
    const warning = compose.locator('[data-bounce]');
    await expect(warning).toHaveAttribute('role', 'alert');
    await expect(warning).toContainText(text['email.bounce.title']);
    await expect(warning).toContainText(bounced.email);
    await expect(warning).toContainText('550 5.1.1 no such user here');
    const send = compose.getByRole('button', { name: text['email.send'], exact: true });
    await expect(send).toBeDisabled();
    await warning.getByRole('button', { name: text['email.bounce.confirm'], exact: true }).click();
    await expect(warning).toBeHidden();
    await expect(send).toBeEnabled();
    const cleared = await api(request, 'query?q=' + encodeURIComponent(`SELECT EmailBouncedDate, EmailBouncedReason FROM Contact WHERE Id = '${bounced.id}'`));
    expect(cleared.records.map((r: Record<string, unknown>) => [r.EmailBouncedDate, r.EmailBouncedReason])).toEqual([[null, null]]);
    await compose.getByRole('button', { name: text['action.cancel'], exact: true }).click();
    await expect(compose).toBeHidden();

    // A list email to two Contacts chosen in a list (D80-16, D80-20).
    await page.goto('/#/o/Contact');
    await expect(page.locator('main h1')).toBeVisible();
    await page.getByRole('combobox', { name: text['listView.picker'] }).selectOption({ label: prefix });
    for (const p of people) {
      const row = page.getByRole('row').filter({ hasText: p.lastName });
      await expect(row).toHaveCount(1);
      await row.getByRole('checkbox').check();
    }
    await page.getByRole('button', { name: text['listEmail.send'], exact: true }).click();
    const mailer = page.getByRole('dialog', { name: text['listEmail.title'], exact: true });
    await expect(mailer).toBeVisible();
    await mailer.getByLabel(text['email.template'], { exact: true }).selectOption({ label });
    await mailer.locator('[data-send]').click();
    await expect(mailer.locator('[data-result]')).toBeVisible({ timeout: 30_000 });
    const href = await mailer.getByRole('link', { name: text['listEmail.viewList'], exact: true }).getAttribute('href');
    await mailer.locator('footer').getByRole('button', { name: text['action.close'], exact: true }).click();
    await expect(page.getByRole('button', { name: text['listEmail.send'], exact: true })).toBeFocused();
    await page.goto(new URL(href!, page.url()).href);
    await expect(mailer).toBeHidden();
    const detail = page.getByRole('dialog', { name: text['listEmail.detailTitle'] });
    await expect(detail).toBeVisible();
    const sent = detail.getByRole('cell', { name: text['listEmail.status.sent'], exact: true });
    // The mail worker prepares and sends each person in the background; Refresh reads the list again.
    await expect.poll(async () => {
      await detail.getByRole('button', { name: text['listEmail.refresh'], exact: true }).click();
      return sent.count();
    }, { timeout: 180_000, intervals: [2_000] }).toBe(2);

    const delivered = await waitForSinkMessages(sink, m => people.some(p => m.to.includes(p.email)), people.length, 180_000);
    expect(delivered).toHaveLength(people.length);
    for (const p of people) {
      const own = delivered.filter(m => m.to.includes(p.email));
      expect(own).toHaveLength(1);
      expect(own[0]!.to, 'one recipient each').toEqual([p.email]);
      expect(sinkHeader(own[0]!, 'Subject')).toBe(subjectOf(p.lastName));
    }
  }, cleanup);
});
