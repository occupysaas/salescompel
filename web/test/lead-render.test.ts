import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import { fileURLToPath } from 'node:url';
import { createServer } from 'vite';
import { createSSRApp, h } from 'vue';
import { renderToString } from 'vue/server-renderer';
import { createMemoryHistory, createRouter, RouterView } from 'vue-router';
import { RecordState } from '../src/records/record-state.ts';
import { LeadConvertState } from '../src/records/lead-convert-state.ts';
test('Lead actions, converted links, keyboard path and conversion form labels render accessibly', async () => {
  const server = await createServer({ root: fileURLToPath(new URL('../', import.meta.url)), optimizeDeps: { noDiscovery: true }, server: { middlewareMode: true, ws: false, watch: null } });
  try {
    const catalog = JSON.parse(await readFile(new URL('../../locales/messages/en_US.json', import.meta.url), 'utf8'));
    const { i18n, language } = await server.ssrLoadModule('/src/i18n.ts'); i18n.global.setLocaleMessage('en_US', catalog); i18n.global.locale.value = 'en_US';
    const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:pathMatch(.*)*', component: {} }] }); await router.push('/');
    const { default: view } = await server.ssrLoadModule('/src/records/RecordView.vue');
    const render = (component: any, state: any) => renderToString(createSSRApp({ render: () => h(component, { state }, { default: () => h('button', 'Add to Campaign') }) }).use(router).use(i18n));
    const state = new RecordState(); Object.assign(state, { object: 'Lead', id: 'lead', convertLeads: true, accountCreateable: true, contactCreateable: true, description: { name: 'Lead', fields: [], updateable: true } });
    assert.match(await render(view, state), /href="\/r\/Lead\/lead\/convert"/);
    assert.match(await render(view, state), /Add to Campaign/);
    for (const key of ['convertLeads', 'accountCreateable', 'contactCreateable'] as const) {
      state[key] = false; assert.doesNotMatch(await render(view, state), /href="\/r\/Lead\/lead\/convert"/); state[key] = true;
    }
    state.record = { IsConverted: true, ConvertedAccountId: 'account', ConvertedContactId: 'contact', ConvertedOpportunityId: 'opportunity' };
    const html = await render(view, state);
    assert.doesNotMatch(html, /Add to Campaign/);
    for (const [object, id] of [['Account', 'account'], ['Contact', 'contact'], ['Opportunity', 'opportunity']]) assert.ok(html.includes(`href="/r/${object}/${id}"`));
    assert.doesNotMatch(html, /href="\/r\/Lead\/lead\/(edit|convert)"/);
    const { default: path } = await server.ssrLoadModule('/src/records/SalesPath.vue');
    const pathHtml = await renderToString(createSSRApp({ render: () => h(path, { mode: 'lead', statuses: [{ ApiName: 'open', MasterLabel: 'API status', SortOrder: 1, IsConverted: false }], stages: [], current: 'open', canEdit: false, busy: false }) }).use(i18n));
    assert.match(pathHtml, /<button[^>]*aria-disabled="true"[^>]*>\s*<bdi[^>]*>API status/); assert.doesNotMatch(pathHtml, /<button[^>]* disabled/);
    language.value = 'iw';
    const rtlHtml = await renderToString(createSSRApp({ render: () => h(path, { mode: 'lead', statuses: [], stages: [], current: '', canEdit: false, busy: false }) }).use(i18n));
    assert.match(rtlHtml, /dir="rtl"/); language.value = 'en_US';
    const { default: leadForm } = await server.ssrLoadModule('/src/records/LeadConvertForm.vue');
    // The form registers leave guards, so it renders as a route's component.
    const form = { props: ['state'], render() { return h(leadForm, { state: this.state }); } };
    const formRouter = createRouter({ history: createMemoryHistory(), routes: [{ path: '/', component: form }] });
    const renderForm = async (state: any) => { await formRouter.push('/'); return renderToString(createSSRApp({ render: () => h(RouterView, null, { default: ({ Component }: any) => h(Component, { state }) }) }).use(formRouter).use(i18n)); };
    const conversion = new LeadConvertState(); Object.assign(conversion, { loaded: true, leadUpdateable: true, convertLeads: true, accountCreateable: true, contactCreateable: true, opportunityCreateable: true, convertedStatuses: [{ ApiName: 'c', MasterLabel: 'Converted API label' }, { ApiName: 'd', MasterLabel: 'Other' }] });
    await assert.rejects(conversion.submit());
    assert.match(await renderForm(conversion), /role="alert"[^>]*><bdi[^>]*>Lead conversion is unavailable\.<\/bdi>/);
    const formHtml = await renderForm(conversion);
    const selects = [...formHtml.matchAll(/<select\b([^>]*)>/g)]; assert.ok(selects.length > 0);
    for (const match of selects) assert.match(match[1]!, /aria-label="[^"]+"/);
    assert.match(formHtml, /Converted API label/);
    const inputs = [...formHtml.matchAll(/<input\b[^>]*>/g)];
    const labelledInputs = [...formHtml.matchAll(/<label\b[^>]*>[^<]*<input\b[^>]*>/g)];
    const explicitLabels = [...formHtml.matchAll(/<label for="([^"]+)">[^<]+<\/label>/g)];
    const associatedInputs = inputs.filter(([input]) => explicitLabels.some(([, id]) => input.includes(` id="${id}"`)));
    assert.ok(inputs.length >= 5); assert.equal(labelledInputs.length + associatedInputs.length, inputs.length);
    // A successful convert does not announce "unavailable" while the modal closes.
    Object.assign(conversion, { error: '', result: { accountId: 'a', contactId: 'c', opportunityId: null } });
    assert.doesNotMatch(await renderForm(conversion), /Lead conversion is unavailable/);
    conversion.result = null;
    conversion.opportunityCreateable = false;
    assert.doesNotMatch(await renderForm(conversion), /Opportunity name|aria-label="Opportunity"|type="checkbox"/i);
    state.record.ConvertedOpportunityId = null;
    assert.doesNotMatch(await render(view, state), /href="\/r\/Opportunity\//);
    for (const locale of ['en_US', 'de', 'fr', 'pt_BR', 'iw']) {
      const messages = JSON.parse(await readFile(new URL(`../../locales/messages/${locale}.json`, import.meta.url), 'utf8'));
      for (const key of Object.keys(catalog).filter(key => key.startsWith('lead.'))) assert.ok(messages[key], `${locale}: ${key}`);
    }
  } finally { await server.close(); }
});
