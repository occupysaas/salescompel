<script setup lang="ts">
// Setup → Territories (Plan 82): the territory models, and the hierarchy of the chosen one. A model is activated or
// archived here and the active model's assignment rules are run; a territory opens in a full-page modal.
import { computed, reactive, ref, onBeforeUnmount, useId } from 'vue';
import { t, language, languages } from '../i18n';
import { TerritoryListState } from './territory-state.ts';
import type { TerritoryModel } from './territories-api.ts';
import { failureTime } from './flow-failures.ts';
import { onModalClosed } from '../app/route-modal.ts';
import AppModal from '../app/AppModal.vue';
import LoadingSpinner from '../app/LoadingSpinner.vue';
import RequestError from '../app/RequestError.vue';
const props = defineProps<{ state?: TerritoryListState }>();
const state = reactive(props.state ?? new TerritoryListState(t));
if (!props.state) void state.load();
onModalClosed(() => { void state.load(true); });
onBeforeUnmount(() => state.cancel());
const id = useId();
const locale = computed(() => languages.find(l => l.code === language.value)?.bcp47 ?? 'en-US');
const time = (value: string | null) => value ? failureTime(value, locale.value) : t('setup.territories.never');
const stateName = (value: string) => ['Planning', 'Active', 'Archived'].includes(value) ? t(`setup.territories.state.${value}`) : value;
const level = (value: string) => ['None', 'Read', 'Edit', 'All'].includes(value) ? t(`setup.territories.level.${value}`) : value;
// Activating and archiving change who can see which accounts, and archiving can't be undone: both ask first.
const confirm = ref<InstanceType<typeof AppModal>>();
const pending = ref<{ model: TerritoryModel; archive: boolean } | null>(null);
function ask(model: TerritoryModel, archive: boolean) { pending.value = { model, archive }; state.actionError = ''; confirm.value?.open(); }
function closeConfirm() { confirm.value?.close(); pending.value = null; }
async function confirmed() {
  const p = pending.value;
  if (p && await (p.archive ? state.archive(p.model) : state.activate(p.model))) closeConfirm();
}
</script>
<template>
  <section :aria-busy="state.loading">
    <nav :aria-label="t('setup.breadcrumb')"><RouterLink to="/setup">{{ t('setup.title') }}</RouterLink> › {{ t('setup.territories.title') }}</nav>
    <h1 tabindex="-1">{{ t('setup.territories.title') }}</h1>
    <p>{{ t('setup.territories.hint') }}</p>
    <p v-if="state.error" class="p-error" role="alert"><RequestError :code="state.error" bare />
      <button type="button" @click="state.load()">{{ t('app.retry') }}</button>
    </p>
    <LoadingSpinner v-if="state.loading && !state.models.length" />
    <template v-else-if="state.models.length">
      <div class="p-table-wrap">
        <table>
          <caption>{{ t('setup.territories.models') }}</caption>
          <thead><tr>
            <th scope="col">{{ t('setup.territories.name') }}</th><th scope="col">{{ t('setup.territories.stateLabel') }}</th>
            <th scope="col">{{ t('setup.territories.rulesLastRun') }}</th><th scope="col">{{ t('setup.territories.actions') }}</th>
          </tr></thead>
          <tbody><tr v-for="model in state.models" :key="model.id" :data-model="model.developerName">
            <th scope="row"><bdi>{{ model.name }}</bdi></th>
            <td>{{ stateName(model.state) }}</td>
            <td>{{ time(model.lastRunRulesEndDate) }}</td>
            <td class="p-actions">
              <button v-if="model.state === 'Planning'" type="button" :disabled="state.busy" :aria-label="t('setup.territories.activateNamed', { name: model.name })" @click="ask(model, false)">{{ t('setup.territories.activate') }}</button>
              <template v-if="model.state === 'Active'">
                <button type="button" :disabled="state.busy" @click="state.runRules()">{{ t('setup.territories.runRules') }}</button>
                <button type="button" :disabled="state.busy" :aria-label="t('setup.territories.archiveNamed', { name: model.name })" @click="ask(model, true)">{{ t('setup.territories.archive') }}</button>
              </template>
            </td>
          </tr></tbody>
        </table>
      </div>
      <p v-if="state.actionError && !pending" class="p-error" role="alert"><RequestError :code="state.actionError" bare /></p>
      <p v-if="state.notice" role="status">{{ state.notice }}</p>
      <h2>{{ t('setup.territories.hierarchy') }}</h2>
      <p class="choose">
        <label :for="`${id}-model`">{{ t('setup.territories.model') }}</label>
        <select :id="`${id}-model`" :value="state.modelId" :disabled="state.loading || state.busy" @change="state.select(($event.target as HTMLSelectElement).value)">
          <option v-for="model in state.models" :key="model.id" :value="model.id">{{ model.name }} ({{ stateName(model.state) }})</option>
        </select>
      </p>
      <div v-if="state.rows.length" class="p-table-wrap">
        <table>
          <caption>{{ t('setup.territories.hierarchyOf', { name: state.model?.name ?? '' }) }}</caption>
          <thead><tr>
            <th scope="col">{{ t('setup.territories.territory') }}</th><th scope="col">{{ t('setup.territories.type') }}</th>
            <th scope="col">{{ t('setup.territories.accountAccess') }}</th><th scope="col">{{ t('setup.territories.opportunityAccess') }}</th>
            <th scope="col">{{ t('setup.territories.contactAccess') }}</th>
          </tr></thead>
          <tbody><tr v-for="row in state.rows" :key="row.territory.id">
            <th scope="row" :style="{ paddingInlineStart: `${row.depth * 1.5 + .5}rem` }">
              <span v-if="row.depth" class="p-sr-only">{{ t('setup.territories.depth', { depth: row.depth + 1 }) }} </span>
              <RouterLink :to="`/setup/territories/${encodeURIComponent(row.territory.id)}`"><bdi>{{ row.territory.name || row.territory.developerName }}</bdi></RouterLink>
            </th>
            <td><bdi>{{ row.territory.type }}</bdi></td>
            <td>{{ level(row.territory.accountAccess) }}</td>
            <td>{{ level(row.territory.opportunityAccess) }}</td>
            <td>{{ level(row.territory.contactAccess) }}</td>
          </tr></tbody>
        </table>
      </div>
      <p v-else-if="!state.loading" role="status">{{ t('setup.territories.noTerritories') }}</p>
    </template>
    <p v-else-if="!state.loading && !state.error" role="status">{{ t('setup.territories.empty') }}</p>
    <LoadingSpinner v-if="state.loading && state.models.length" inline />
    <AppModal ref="confirm" :title="pending?.archive ? t('setup.territories.archiveTitle') : t('setup.territories.activateTitle')" :busy="state.busy" :error="pending ? state.actionError : ''" initial-focus="[data-initial]" @close="closeConfirm">
      <p>{{ t(pending?.archive ? 'setup.territories.archiveConfirm' : 'setup.territories.activateConfirm', { name: pending?.model.name ?? '' }) }}</p>
      <template #footer>
        <button type="button" data-initial :disabled="state.busy" @click="closeConfirm">{{ t('action.cancel') }}</button>
        <button type="button" :class="{ 'p-danger': pending?.archive }" :disabled="state.busy" @click="confirmed">{{ t(pending?.archive ? 'setup.territories.archive' : 'setup.territories.activate') }}</button>
      </template>
    </AppModal>
  </section>
</template>
<style scoped>
th, td { text-align: start; }
th[scope="row"] { font-weight: normal; }
.choose { display: flex; align-items: center; gap: .75rem; flex-wrap: wrap; }
.p-actions { gap: .75rem; }
</style>
