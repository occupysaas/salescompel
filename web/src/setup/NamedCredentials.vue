<script setup lang="ts">
// Setup → Named Credentials (Plan 104): two tabs list the Named and the External Credentials in the order the server
// answers. The tab is in the address (?tab=external), so a reload and the modals' close keep it. New and a credential's
// name open its editor, a full-page modal with its own address (docs/ui-ux.md); the lists reload when one closes.
import { computed, nextTick, reactive, ref, useId } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import { t, language, languages } from '../i18n';
import { layers, onModalClosed, pageRoute } from '../app/route-modal.ts';
import LoadingSpinner from '../app/LoadingSpinner.vue';
import RequestError from '../app/RequestError.vue';
import { CredentialListState, credentialsApi, valueLabel, type CredentialsApi } from './credentials-api.ts';
const props = defineProps<{ api?: CredentialsApi }>();
const state = reactive(new CredentialListState(props.api ?? credentialsApi(), t)) as CredentialListState;
void state.load();
onModalClosed(() => { void state.load(true); });
const id = useId();
const TABS = ['named', 'external'] as const;
type Tab = typeof TABS[number];
const route = useRoute(), router = useRouter();
// The page's own route, also while an editor is open over it.
const page = computed(() => (layers.value ? pageRoute.value : route));
const tab = computed<Tab>(() => page.value.query.tab === 'external' ? 'external' : 'named');
const namedTab = ref<HTMLButtonElement>(), externalTab = ref<HTMLButtonElement>();
const rtl = computed(() => languages.find(l => l.code === language.value)?.direction === 'rtl');
const enc = encodeURIComponent;
async function select(next: Tab, focus = false) {
  if (next !== tab.value) {
    const { tab: _, ...query } = page.value.query;
    await router.replace({ path: page.value.path, query: next === 'external' ? { ...query, tab: 'external' } : query });
  }
  if (focus) { await nextTick(); (next === 'named' ? namedTab : externalTab).value?.focus(); }
}
// Arrow keys move between the tabs (mirrored right to left), Home and End go to the first and the last.
function onTabKey(event: KeyboardEvent) {
  const at = TABS.indexOf(tab.value), last = TABS.length - 1;
  const forward = rtl.value ? 'ArrowLeft' : 'ArrowRight', back = rtl.value ? 'ArrowRight' : 'ArrowLeft';
  const next = event.key === 'Home' ? 0 : event.key === 'End' ? last : event.key === forward ? (at === last ? 0 : at + 1)
    : event.key === back ? (at === 0 ? last : at - 1) : -1;
  if (next < 0) return;
  event.preventDefault();
  void select(TABS[next]!, true);
}
const tabId = (name: Tab) => `${id}-tab-${name}`, panelId = (name: Tab) => `${id}-panel-${name}`;
</script>
<template>
  <section :aria-busy="state.loading">
    <nav :aria-label="t('setup.breadcrumb')"><RouterLink to="/setup">{{ t('setup.title') }}</RouterLink> › {{ t('setup.credentials.title') }}</nav>
    <h1 tabindex="-1">{{ t('setup.credentials.title') }}</h1>
    <p>{{ t('setup.credentials.hint') }}</p>
    <div role="tablist" class="tabs" :aria-label="t('setup.credentials.title')" @keydown="onTabKey">
      <button :id="tabId('named')" ref="namedTab" type="button" role="tab" :aria-selected="tab === 'named' ? 'true' : 'false'" :aria-controls="panelId('named')"
        :tabindex="tab === 'named' ? 0 : -1" data-tab="named" @click="select('named')">{{ t('setup.credentials.namedTab') }}</button>
      <button :id="tabId('external')" ref="externalTab" type="button" role="tab" :aria-selected="tab === 'external' ? 'true' : 'false'" :aria-controls="panelId('external')"
        :tabindex="tab === 'external' ? 0 : -1" data-tab="external" @click="select('external')">{{ t('setup.credentials.externalTab') }}</button>
    </div>
    <p v-if="state.error" class="p-error" role="alert"><RequestError :code="state.error" bare />
      <button type="button" @click="state.load()">{{ t('app.retry') }}</button></p>
    <div :id="panelId('named')" role="tabpanel" :aria-labelledby="tabId('named')" :hidden="tab !== 'named'" tabindex="0" data-panel="named">
      <div class="bar"><h2>{{ t('setup.credentials.namedTab') }}</h2>
        <RouterLink class="p-primary" to="/setup/named-credentials/new" data-new="named">{{ t('setup.credentials.newNamed') }}</RouterLink></div>
      <LoadingSpinner v-if="state.loading && !state.named.length" />
      <div v-else-if="state.named.length" class="p-table-wrap">
        <table>
          <caption class="p-sr-only">{{ t('setup.credentials.namedTab') }}</caption>
          <thead><tr>
            <th scope="col">{{ t('setup.credentials.name') }}</th><th scope="col">{{ t('setup.credentials.label') }}</th>
            <th scope="col">{{ t('setup.credentials.kindLabel') }}</th><th scope="col">{{ t('setup.credentials.url') }}</th>
            <th scope="col">{{ t('setup.credentials.calloutStatus') }}</th>
          </tr></thead>
          <tbody><tr v-for="nc in state.named" :key="nc.name" :data-named="nc.name">
            <th scope="row"><RouterLink :to="`/setup/named-credentials/${enc(nc.name)}/edit`"><bdi>{{ nc.name }}</bdi></RouterLink></th>
            <td><bdi>{{ nc.label }}</bdi></td>
            <td>{{ valueLabel(t, 'kind', nc.kind) }}</td>
            <td><bdi dir="ltr">{{ nc.url }}</bdi></td>
            <td>{{ valueLabel(t, 'status', nc.calloutStatus) }}</td>
          </tr></tbody>
        </table>
      </div>
      <p v-else-if="!state.loading && !state.error" role="status">{{ t('setup.credentials.noNamed') }}</p>
      <LoadingSpinner v-if="state.loading && state.named.length" inline />
    </div>
    <div :id="panelId('external')" role="tabpanel" :aria-labelledby="tabId('external')" :hidden="tab !== 'external'" tabindex="0" data-panel="external">
      <div class="bar"><h2>{{ t('setup.credentials.externalTab') }}</h2>
        <RouterLink class="p-primary" to="/setup/external-credentials/new" data-new="external">{{ t('setup.credentials.newExternal') }}</RouterLink></div>
      <LoadingSpinner v-if="state.loading && !state.external.length" />
      <div v-else-if="state.external.length" class="p-table-wrap">
        <table>
          <caption class="p-sr-only">{{ t('setup.credentials.externalTab') }}</caption>
          <thead><tr>
            <th scope="col">{{ t('setup.credentials.name') }}</th><th scope="col">{{ t('setup.credentials.label') }}</th>
            <th scope="col">{{ t('setup.credentials.protocolLabel') }}</th><th scope="col">{{ t('setup.credentials.principals') }}</th>
          </tr></thead>
          <tbody><tr v-for="ec in state.external" :key="ec.name" :data-external="ec.name">
            <th scope="row"><RouterLink :to="`/setup/external-credentials/${enc(ec.name)}/edit`"><bdi>{{ ec.name }}</bdi></RouterLink></th>
            <td><bdi>{{ ec.label }}</bdi></td>
            <td>{{ valueLabel(t, 'protocol', ec.protocol) }}</td>
            <td>{{ ec.principals.length }}</td>
          </tr></tbody>
        </table>
      </div>
      <p v-else-if="!state.loading && !state.error" role="status">{{ t('setup.credentials.noExternal') }}</p>
      <LoadingSpinner v-if="state.loading && state.external.length" inline />
    </div>
  </section>
</template>
<style scoped>
th, td { text-align: start; }
th[scope="row"] { font-weight: normal; }
.tabs { display: flex; gap: .25rem; border-block-end: 1px solid var(--p-hair, currentColor); margin-block: 1rem; }
.tabs [role="tab"] { border: 0; border-block-end: 3px solid transparent; background: none; padding: .5rem .75rem; cursor: pointer; }
.tabs [role="tab"][aria-selected="true"] { border-block-end-color: var(--p-selected-rule, currentColor); font-weight: 600; }
.bar { display: flex; align-items: center; justify-content: space-between; gap: 1rem; }
</style>
