import { expect, type APIRequestContext } from '@playwright/test';
import { api, messagesFor, save, signIn, test } from './helpers/app-session';
import { removeLeadFixtures, type LeadFixtures } from '../../compat/clients/node/src/candidate-leads-cleanup.ts';
import { withReportCleanup } from '../../compat/clients/node/src/candidate-reports-assertions.ts';
import { deployZip, destructiveZip, wrap } from '../../compat/clients/node/src/metadata-zip.ts';
import { chooseLanguage } from './helpers/header';

const OBJECT = 'Compat_P35_Web__c';
const type = (name: string) => `<recordTypes><fullName>${name}</fullName><active>true</active><label>${name.replace(/_/g, ' ')}</label></recordTypes>`;
const object = wrap('CustomObject', `<deploymentStatus>Deployed</deploymentStatus><label>Compat P35 Web</label><nameField><label>Web Name</label><type>Text</type></nameField><pluralLabel>Compat P35 Webs</pluralLabel>${type('Web_Type_One')}${type('Web_Type_Two')}<sharingModel>ReadWrite</sharingModel>`);
const admin = wrap('Profile', `<objectPermissions><allowCreate>true</allowCreate><allowDelete>true</allowDelete><allowEdit>true</allowEdit><allowRead>true</allowRead><modifyAllRecords>true</modifyAllRecords><object>${OBJECT}</object><viewAllRecords>true</viewAllRecords></objectPermissions>`
  + ['Web_Type_One', 'Web_Type_Two'].map((n, i) => `<recordTypeVisibilities><default>${i === 0}</default><recordType>${OBJECT}.${n}</recordType><visible>true</visible></recordTypeVisibilities>`).join(''));
const setup = deployZip({ CustomObject: [OBJECT], Profile: ['Admin'] }, { 'objects/Compat_P35_Web__c.object': object, 'profiles/Admin.profile': admin });
const teardown = destructiveZip({ RecordType: [`${OBJECT}.Web_Type_One`, `${OBJECT}.Web_Type_Two`], CustomObject: [OBJECT] });

// Deploys over the REST endpoint and waits for the result.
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

for (const locale of ['en_US', 'iw']) test(`record type journey ${locale}`, async ({ page, request, users }) => {
  const text = messagesFor(locale), cleanup: LeadFixtures = [];
  const name = `p35-browser-${locale}-${process.env.CANDIDATE_RUN_ID}`;
  await withReportCleanup(async () => {
    await deploy(request, setup);
    await signIn(page, users.admin, '#/o/' + OBJECT);
    await chooseLanguage(page, locale);
    await expect(page.locator('html')).toHaveAttribute('dir', locale === 'iw' ? 'rtl' : 'ltr');
    await page.getByRole('link', { name: text['action.new'], exact: true }).click();
    // The record type choice is the first step inside the New modal.
    const form = page.getByRole('dialog', { name: `${text['editor.new']} Compat P35 Web`, exact: true });
    const picker = form.getByRole('group', { name: text['recordType.choose'], exact: true });
    await expect(picker).toBeVisible();
    await expect(picker.getByRole('radio', { name: 'Web Type One' })).toBeFocused();
    await expect(picker.getByRole('radio')).toHaveCount(2);
    await expect(picker.getByRole('radio', { name: 'Web Type One' })).toBeChecked();
    await picker.getByRole('radio', { name: 'Web Type Two' }).check();
    await form.getByRole('button', { name: text['recordType.next'], exact: true }).click();
    await expect(picker).toBeHidden();
    await form.getByLabel('Web Name', { exact: true }).fill(name);
    await save(page);
    cleanup.push([OBJECT, page.url().split('/').at(-1)!]);
    const shown = page.getByRole('dialog').locator('dl').filter({ has: page.getByText(text['recordType.label'], { exact: true }) }).locator('dd');
    await expect(shown).toHaveText('Web Type Two');
    const row = await api(request, `query?q=${encodeURIComponent(`SELECT RecordType.DeveloperName FROM ${OBJECT} WHERE Name = '${name}'`)}`);
    expect(row.records[0].RecordType.DeveloperName).toBe('Web_Type_Two');
  }, async () => {
    await removeLeadFixtures(cleanup, 'browser admin', (object, id) => api(request, `sobjects/${object}/${id}`, 'DELETE'));
    await deploy(request, teardown);
  });
});
