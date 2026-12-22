import { expect, type APIRequestContext } from '@playwright/test';
import { api, messagesFor, signIn, test } from './helpers/app-session';
import { withReportCleanup } from '../../compat/clients/node/src/candidate-reports-assertions.ts';
import { deployZip, destructiveZip, wrap } from '../../compat/clients/node/src/metadata-zip.ts';
import { sinkHeader, waitForSinkMessages } from '../../compat/clients/node/src/smtp-sink-messages.ts';

// Plan 79: on a Contact, pick a Classic template from a Public folder, attach one of the record's files and send.
// Activity History shows the merged subject; the run's SMTP sink holds the message with the file.

// Deploys over the REST endpoint and waits for the result, as flows.spec.ts does.
async function deploy(request: APIRequestContext, zip: Buffer) {
  const headers = { Authorization: `Bearer ${process.env.CANDIDATE_TOKEN}` };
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

test('email template journey en_US', async ({ page, request, users }) => {
  // Three metadata deploys (up to 60 s each) and the page journey: a deadline only a hang reaches.
  test.setTimeout(240000);
  const sink = process.env.SALESCOMPEL_ACCEPTANCE_SMTP_DIR!;
  expect(sink, 'the run sets the SMTP sink directory').toBeTruthy();
  const text = messagesFor('en_US');
  const suffix = process.env.CANDIDATE_RUN_ID!.replace(/[^A-Za-z0-9]/g, '').slice(-12);
  const folder = `P79Web_${suffix}`;
  const template = `P79WebText_${suffix}`;
  const label = `P79 Web ${suffix}`;
  const name = `p79-browser-${suffix}`;
  const address = name.toLowerCase() + '@example.com';
  // The template's subject merges the Contact's last name (D79-01).
  const subject = `P79 web note for ${name}`;
  const fileTitle = `p79-web-${suffix.toLowerCase()}.txt`;
  const fileBytes = Buffer.from(`P79 browser attachment ${suffix}.\n`);
  let account = '';
  let contact = '';
  let document = '';
  let deployed = false;
  const cleanup = async () => {
    const found = await api(request, 'query?q=' + encodeURIComponent(`SELECT Id FROM EmailMessage WHERE Subject = '${subject}'`));
    for (const { Id } of found.records as { Id: string }[]) await api(request, 'sobjects/EmailMessage/' + Id, 'DELETE');
    if (document) await api(request, 'sobjects/ContentDocument/' + document, 'DELETE');
    if (contact) await api(request, 'sobjects/Contact/' + contact, 'DELETE');
    if (account) await api(request, 'sobjects/Account/' + account, 'DELETE');
    if (deployed) {
      await deploy(request, destructiveZip({ EmailTemplate: [`${folder}/${template}`] }));
      await deploy(request, destructiveZip({ EmailTemplate: [folder] }));
    }
  };
  await withReportCleanup(async () => {
    deployed = true;
    await deploy(request, deployZip({ EmailTemplate: [folder, `${folder}/${template}`] }, {
      [`email/${folder}-meta.xml`]: wrap('EmailFolder', `<accessType>Public</accessType><name>${label}</name>`),
      [`email/${folder}/${template}.email`]: 'Hello {!Contact.LastName}, this note comes from the browser journey.\n',
      [`email/${folder}/${template}.email-meta.xml`]: wrap('EmailTemplate',
        `<available>true</available><encodingKey>UTF-8</encodingKey><name>${label}</name><subject>P79 web note for {!Contact.LastName}</subject><type>text</type><uiType>Aloha</uiType>`),
    }));
    ({ id: account } = await api(request, 'sobjects/Account', 'POST', { Name: name, OwnerId: users.admin.id }));
    ({ id: contact } = await api(request, 'sobjects/Contact', 'POST', { LastName: name, Email: address, AccountId: account, OwnerId: users.admin.id }));
    // One file on the Contact, linked through FirstPublishLocationId.
    const { id: version } = await api(request, 'sobjects/ContentVersion', 'POST', {
      Title: fileTitle, PathOnClient: fileTitle, VersionData: fileBytes.toString('base64'), FirstPublishLocationId: contact,
    });
    const versions = await api(request, 'query?q=' + encodeURIComponent(`SELECT ContentDocumentId FROM ContentVersion WHERE Id = '${version}'`));
    document = versions.records[0].ContentDocumentId;

    await signIn(page, users.admin, '#/r/Contact/' + contact);
    // A Contact page has other buttons named like the field; the one that composes sits in Open Activities.
    const open = page.locator('section', { has: page.getByRole('heading', { name: text['activity.open'], exact: true }) });
    await open.getByRole('button', { name: text['activity.email'], exact: true }).click();
    const dialog = page.getByRole('dialog', { name: text['email.title'] });
    await expect(dialog).toBeVisible();
    await expect(dialog.getByLabel(text['email.to'], { exact: true })).toHaveValue(address);
    await dialog.getByLabel(text['email.template'], { exact: true }).selectOption({ label });
    // The chosen template shows its unmerged subject (D79-16).
    await expect(dialog.getByText('P79 web note for {!Contact.LastName}', { exact: true })).toBeVisible();
    const files = dialog.getByRole('group', { name: text['email.recordFiles'] });
    await files.getByRole('checkbox', { name: fileTitle }).check();
    await expect(dialog.getByRole('list', { name: text['email.attachments'] })).toContainText(fileTitle);
    await dialog.getByRole('button', { name: text['email.send'], exact: true }).click();
    // The dialog closes once the mail is sent and logged; if it stays, its alert says why.
    await expect.poll(async () => (await dialog.isVisible())
      ? (await dialog.getByRole('alert').allTextContents()).join(' ').trim() || 'still sending'
      : 'closed', { timeout: 30_000 }).toBe('closed');
    const history = page.getByRole('table', { name: text['activity.history'], exact: true });
    await expect(history.getByRole('link', { name: 'Email: ' + subject, exact: true })).toBeVisible();

    const delivered = await waitForSinkMessages(sink, m => sinkHeader(m, 'Subject') === subject);
    expect(delivered).toHaveLength(1);
    expect(delivered[0]!.to).toEqual([address]);
    expect(delivered[0]!.data).toContain(`Hello ${name}, this note comes from the browser journey.`);
    // The file is one base64 line: short enough for the encoder not to wrap it.
    expect(delivered[0]!.data).toMatch(new RegExp(`filename="?${fileTitle.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}"?`));
    expect(delivered[0]!.data).toContain(fileBytes.toString('base64'));
  }, cleanup);
});
