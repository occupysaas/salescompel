import { expect, type APIRequestContext } from '@playwright/test';
import { api, messagesFor, signIn, test } from './helpers/app-session';
import { chooseLanguage } from './helpers/header';
import { withReportCleanup } from '../../compat/clients/node/src/candidate-reports-assertions.ts';
import { deployZip, destructiveZip, wrap } from '../../compat/clients/node/src/metadata-zip.ts';

// Plan 105: Setup → External Services. A deploy brings a Named Credential; the admin then creates an External
// Service from a pasted OpenAPI document (validate, the operation picked, save) and an HTTP Callout from a sample
// response (the inferred types shown, save). A flow that names the External Service's action is deployed as a draft:
// deleting the HTTP Callout succeeds, deleting the External Service is refused while that flow exists. No callout is
// made; every value is synthetic.
test.describe.configure({ mode: 'serial' });

// Deploys over the REST endpoint and waits for the result (as flows.spec.ts does).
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

// A Legacy Named Credential without authentication. Nothing calls it: no flow of this journey runs.
const namedFile = wrap('NamedCredential', '<endpoint>https://api.example.com</endpoint><label>P105 Web</label>' +
  '<namedCredentialType>Legacy</namedCredentialType><principalType>Anonymous</principalType><protocol>NoAuthentication</protocol>');

// One GET whose 200 answer is a small object: one operation to pick.
const OPERATION = 'getNote';
const notesDocument = JSON.stringify({
  openapi: '3.0.3',
  info: { title: 'P105 Web Notes', version: '1' },
  paths: { '/notes/{id}': { get: {
    operationId: OPERATION,
    parameters: [{ name: 'id', in: 'path', required: true, schema: { type: 'string' } }],
    responses: { '200': { description: 'One note', content: { 'application/json': { schema: { type: 'object', properties: { title: { type: 'string' } } } } } } },
  } } },
}, null, 2);

// A draft flow that names the External Service's action. Stored, never run: it keeps the registration in use.
const draftFlow = (service: string) => wrap('Flow', '<actionCalls><name>Call</name><label>Call</label><locationX>0</locationX><locationY>0</locationY>' +
  `<actionName>${service}.${OPERATION}</actionName><actionType>externalService</actionType>` +
  '<inputParameters><name>id</name><value><stringValue>n1</stringValue></value></inputParameters></actionCalls>' +
  '<apiVersion>65.0</apiVersion><label>P105 Web Caller</label><processType>AutoLaunchedFlow</processType>' +
  '<start><locationX>0</locationX><locationY>0</locationY><connector><targetReference>Call</targetReference></connector></start>' +
  '<status>Draft</status>');

for (const locale of ['en_US', 'iw']) test(`external services journey ${locale}`, async ({ page, request, users }) => {
  // Three metadata deploys (up to 60 s each), three Setup saves and the page journey: a deadline only a hang reaches.
  test.setTimeout(300_000);
  const text = messagesFor(locale);
  const fill = (key: string, values: Record<string, string>) =>
    Object.entries(values).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, v), text[key]!);
  const tag = locale.replace(/_/g, '') + process.env.CANDIDATE_RUN_ID!.replace(/[^A-Za-z0-9]/g, '').slice(-12);
  // An HTTP Callout's service name takes letters and digits only (S14).
  const named = `P105Web_Named_${tag}`, service = `P105Web_Notes_${tag}`, callout = `P105WebCall${tag}`, flow = `P105Web_Caller_${tag}`;
  const label = `P105 Web Notes ${locale}`;

  await withReportCleanup(async () => {
    await deploy(request, deployZip({ NamedCredential: [named] }, { [`namedCredentials/${named}.namedCredential`]: namedFile }));
    // Sign-in returns only to the routes session_http.go allows, so Setup is opened after it.
    await signIn(page, users.admin);
    await page.goto('/#/setup');
    await expect(page.locator('main h1')).toBeVisible();
    await chooseLanguage(page, locale);
    await expect(page.locator('html')).toHaveAttribute('dir', locale === 'iw' ? 'rtl' : 'ltr');
    await page.locator('main').getByRole('link', { name: text['setup.externalServices.title'], exact: true }).click();
    await expect(page).toHaveURL(/#\/setup\/external-services$/);
    await expect(page.getByRole('heading', { level: 1, name: text['setup.externalServices.title'], exact: true })).toBeVisible();

    // New External Service: Save waits for a valid answer about the form as it is; the one operation is picked.
    await page.getByRole('link', { name: text['setup.externalServices.newService'], exact: true }).click();
    await expect(page).toHaveURL(/#\/setup\/external-services\/new-service$/);
    const create = page.getByRole('dialog', { name: text['setup.externalServices.newService'], exact: true });
    await expect(create).toBeVisible();
    await create.getByLabel(text['setup.externalServices.name']!, { exact: true }).fill(service);
    await create.getByLabel(text['setup.externalServices.label']!, { exact: true }).fill(label);
    await create.getByLabel(text['setup.externalServices.namedCredential']!, { exact: true }).selectOption(named);
    await create.getByLabel(text['setup.externalServices.document']!, { exact: true }).fill(notesDocument);
    const saveService = create.locator('footer').getByRole('button', { name: text['action.save'], exact: true });
    await expect(saveService).toBeDisabled();
    await create.getByRole('button', { name: text['setup.externalServices.validate'], exact: true }).click();
    await expect(create.locator('[data-valid]')).toHaveText(text['setup.externalServices.valid']!);
    await expect(create.getByLabel(OPERATION, { exact: true })).toBeChecked();
    await saveService.click();
    await expect(create).toBeHidden();
    await expect(page).toHaveURL(/#\/setup\/external-services$/);
    const row = page.locator(`[data-service="${service}"]`);
    await expect(row.getByRole('cell')).toHaveText([label, named, '3.0.3', '1',
      text['setup.externalServices.status.Complete']!, text['setup.externalServices.delete']!]);

    // New HTTP Callout: Infer shows the type of the sample's one value; Save stores it.
    await page.getByRole('link', { name: text['setup.externalServices.newCallout'], exact: true }).click();
    await expect(page).toHaveURL(/#\/setup\/http-callouts\/new$/);
    const make = page.getByRole('dialog', { name: text['setup.externalServices.newCallout'], exact: true });
    await expect(make).toBeVisible();
    await make.getByLabel(text['setup.externalServices.serviceName']!, { exact: true }).fill(callout);
    await make.getByLabel(text['setup.externalServices.actionLabel']!, { exact: true }).fill('Get Note');
    await make.getByLabel(text['setup.externalServices.namedCredential']!, { exact: true }).selectOption(named);
    await make.getByLabel(text['setup.externalServices.method']!, { exact: true }).selectOption('GET');
    await make.getByLabel(text['setup.externalServices.path']!, { exact: true }).fill('/notes');
    await make.getByLabel(text['setup.externalServices.responseSample']!, { exact: true }).fill('{"title":"A note"}');
    await make.getByRole('button', { name: text['setup.externalServices.infer'], exact: true }).click();
    const preview = make.locator('[data-preview]');
    await expect(preview.getByRole('heading', { name: text['setup.externalServices.preview'], exact: true })).toBeVisible();
    const title = preview.getByRole('row').filter({ has: page.getByRole('rowheader', { name: 'title', exact: true }) });
    await expect(title.getByRole('cell')).toHaveText(['String']);
    await make.locator('footer').getByRole('button', { name: text['action.save'], exact: true }).click();
    await expect(make).toBeHidden();
    const calloutRow = page.locator(`[data-service="${callout}"]`);
    await expect(calloutRow).toBeVisible();

    // A flow now names the External Service's action.
    await deploy(request, deployZip({ Flow: [flow] }, { [`flows/${flow}.flow`]: draftFlow(service) }));

    // Delete asks first; the HTTP Callout, which no flow uses, goes.
    const deleteTitle = text['setup.externalServices.deleteTitle']!;
    await calloutRow.getByRole('button', { name: fill('setup.externalServices.deleteNamed', { name: callout }), exact: true }).click();
    const confirmCallout = page.getByRole('dialog', { name: `${deleteTitle} ${callout}`, exact: true });
    await expect(confirmCallout).toBeVisible();
    await confirmCallout.locator('footer').getByRole('button', { name: text['setup.externalServices.delete'], exact: true }).click();
    await expect(confirmCallout).toBeHidden();
    await expect(calloutRow).toHaveCount(0);

    // The External Service is refused while the flow uses it: the dialog stays open with the reason, the row stays.
    await row.getByRole('button', { name: fill('setup.externalServices.deleteNamed', { name: service }), exact: true }).click();
    const confirm = page.getByRole('dialog', { name: `${deleteTitle} ${service}`, exact: true });
    await expect(confirm).toBeVisible();
    await confirm.locator('footer').getByRole('button', { name: text['setup.externalServices.delete'], exact: true }).click();
    await expect(confirm.getByRole('alert')).toHaveText(fill('setup.externalServices.inUse', { name: service }));
    await expect(confirm).toBeVisible();
    await confirm.locator('footer').getByRole('button', { name: text['action.cancel'], exact: true }).click();
    await expect(confirm).toBeHidden();
    await expect(row).toBeVisible();
    expect((await api(request, `candidate/externalServices/${encodeURIComponent(service)}`)).name).toBe(service);
  }, async () => {
    // One destructive deploy: the flow first, then the registrations, then the credential. A missing one is a warning.
    await deploy(request, destructiveZip({ Flow: [flow], ExternalServiceRegistration: [service, callout], NamedCredential: [named] }));
  });
});
