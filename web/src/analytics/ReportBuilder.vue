<script setup lang="ts">
import ErrorText from '../app/ErrorText.vue';
import { computed, nextTick, onMounted, onBeforeUnmount, reactive, ref, watch } from 'vue';
import { useRouter } from 'vue-router';
import { useRouteModal } from '../app/route-modal.ts';
import { useModalLeaveGuard } from '../app/modal-leave-guard.ts';
import AppModal from '../app/AppModal.vue';
import { t, language, languages } from '../i18n';
import { objects, loadObjects } from '../app/catalog.ts';
import { corporateCurrency } from '../records/record-data.ts';
import FilterRow from '../records/FilterRow.vue';
import FieldPicker from './FieldPicker.vue';
import GroupingRow from './GroupingRow.vue';
import MeasureRow from './MeasureRow.vue';
import ReportTable from './ReportTable.vue';
import { BuilderState, filterField } from './builder-state.ts';
import type { Definition } from './api.ts';
import LoadingSpinner from '../app/LoadingSpinner.vue';
const props = defineProps<{ id?: string; state?: BuilderState }>();
const router = useRouter();
const { close } = useRouteModal();
const modal = ref<InstanceType<typeof AppModal>>();
const { discard, closed } = useModalLeaveGuard({ requestClose: async () => await modal.value?.requestClose() ?? false, dirty: () => state.dirty, close });
const state = reactive(props.state ?? new BuilderState());
const column = ref(''), filter = ref(''), grouping = ref(''), measure = ref('');
const currency = ref('USD');
const copyOpen = ref(false), copyForm = ref<HTMLFormElement>();
const copy = reactive({ label: '', developerName: '', folder: 'Private' as 'Private' | 'Public' });
function openCopy() { copy.label = `${state.label} ${t('analytics.copy')}`; copy.developerName = `${state.developerName}_copy`; copy.folder = 'Private'; copyOpen.value = true;
  void nextTick(() => copyForm.value?.querySelector<HTMLInputElement>('input')?.focus()); }
const sortDirection = computed({
  get: () => state.definition.sortDirection || 'ASC',
  set: (value: string) => { state.definition.sortDirection = value; },
});
const locale = computed(() => languages.find(l => l.code === language.value)?.bcp47 ?? 'en-US');
const field = (path: string) => state.fields.find(f => f.path === path);
const label = (path: string) => state.isHidden(path) ? t('analytics.hiddenField') : field(path)?.label ?? path;
const locked = computed(() => state.loading || state.saving || (!!state.id && !state.canEdit));
const hiddenGroups = computed(() => state.definition.groupings?.some(g => state.isHidden(g.path)));
async function load() { column.value = ''; filter.value = ''; grouping.value = ''; measure.value = ''; await state.load(props.id); }
onMounted(() => {
  if (!props.state) { void load(); void loadObjects().catch(() => { state.error = 'REQUEST_FAILED'; }); }
  void corporateCurrency().then(v => { currency.value = v; }).catch(() => {});
});
watch(() => props.id, () => { void load(); });
watch(() => state.definition, () => state.schedulePreview(), { deep: true });
onBeforeUnmount(() => state.cancel());
async function save(asCopy = false) { const id = await state.save(asCopy, asCopy ? copy : undefined); if (id) void router.push(`/analytics/reports/${encodeURIComponent(id)}`); }
</script>
<template>
  <AppModal ref="modal" size="full" :title="t('analytics.builder')" :dirty="state.dirty" :busy="state.saving" open-on-mount @close="closed">
  <section :aria-busy="state.loading || state.saving">
    <LoadingSpinner v-if="state.loading" />
    <p v-if="state.error" role="alert"><ErrorText :code="state.error" /><button type="button" @click="load">{{ t('app.retry') }}</button></p>
    <label v-if="!id && !state.id">{{ t('analytics.object') }}
      <select :aria-label="t('analytics.object')" :value="state.definition.object" :disabled="state.loading || state.saving" @change="state.load(undefined, ($event.target as HTMLSelectElement).value)">
        <option value="">{{ t('analytics.chooseObject') }}</option>
        <option v-for="object in objects" :key="object.name" :value="object.name">{{ object.labelPlural }}</option>
      </select>
    </label>
    <template v-if="state.definition.object && !state.loading && (state.fields.length || state.id)">
      <fieldset :disabled="locked">
        <legend>{{ t('analytics.definition') }}</legend>
        <label>{{ t('analytics.name') }}<input v-model="state.label" required maxlength="80" /></label>
        <label>{{ t('analytics.developerName') }}<input v-model="state.developerName" required maxlength="80" /></label>
        <label>{{ t('analytics.description') }}<textarea v-model="state.description" /></label>
        <label>{{ t('analytics.folder') }}<select :aria-label="t('analytics.folder')" v-model="state.folder"><option value="Private">{{ t('analytics.private') }}</option><option v-if="state.canUsePublic" value="Public">{{ t('analytics.public') }}</option></select></label>
        <label>{{ t('analytics.format') }}<select :aria-label="t('analytics.format')" :value="state.definition.format" :disabled="hiddenGroups" @change="state.setFormat(($event.target as HTMLSelectElement).value as Definition['format'])"><option value="Tabular">{{ t('analytics.tabular') }}</option><option value="Summary">{{ t('analytics.summary') }}</option></select></label>
        <label>{{ t('analytics.scope') }}<select :aria-label="t('analytics.scope')" v-model="state.definition.scope"><option value="Everything">{{ t('analytics.everything') }}</option><option value="Mine" :disabled="!state.fields.some(f => f.path === 'OwnerId')">{{ t('analytics.mine') }}</option></select></label>
        <label v-if="state.definition.format === 'Summary'"><input v-model="state.definition.showDetails" type="checkbox" />{{ t('analytics.showDetails') }}</label>
        <section>
          <h2>{{ t('analytics.columns') }}</h2>
          <ol><li v-for="(path, index) in state.definition.columns" :key="index">
            <bdi>{{ label(path) }}</bdi>
            <template v-if="!state.isHidden(path)">
              <button type="button" :disabled="!state.canMoveColumn(index, -1)" @click="state.moveColumn(index, -1)">{{ t('analytics.moveUp') }}</button>
              <button type="button" :disabled="!state.canMoveColumn(index, 1)" @click="state.moveColumn(index, 1)">{{ t('analytics.moveDown') }}</button>
              <button type="button" :disabled="state.definition.columns.length <= 1" @click="state.removeColumn(index)">{{ t('analytics.remove') }}</button>
            </template>
          </li></ol>
          <FieldPicker v-model="column" :fields="state.fields" :label="t('analytics.column')" :disabled="!state.canAddColumn" />
          <button type="button" :disabled="!state.canAddColumn || !column" @click="state.addColumn(column)">{{ t('analytics.addColumn') }}</button>
        </section>
        <section>
          <h2>{{ t('analytics.filters') }}</h2>
          <template v-for="(row, index) in state.definition.filters" :key="index">
            <p v-if="state.isHidden(row.field)">{{ t('analytics.hiddenField') }}</p>
            <FilterRow v-else :object="state.definition.object" :model-value="row" :fields="[]" :selected-field="field(row.field) ? filterField(field(row.field)!) : undefined" :index="index" :disabled="locked" @update:model-value="state.updateFilter(index, $event)" @remove="state.removePart('filters', index)" />
          </template>
          <FieldPicker v-model="filter" :fields="state.fields" :label="t('analytics.filter')" :disabled="!state.canAddFilter" />
          <button type="button" :disabled="!state.canAddFilter || !filter" @click="state.addFilter(filter)">{{ t('analytics.addFilter') }}</button>
        </section>
        <section v-if="state.definition.format === 'Summary'">
          <h2>{{ t('analytics.groupings') }}</h2>
          <template v-for="(row, index) in state.definition.groupings" :key="index">
            <p v-if="state.isHidden(row.path)">{{ t('analytics.hiddenField') }}</p>
            <GroupingRow v-else :model-value="row" :field="field(row.path)" :fields="state.fields" :disabled="locked" @update:model-value="state.updateGrouping(index, $event)" @remove="state.removePart('groupings', index)" />
          </template>
          <FieldPicker v-model="grouping" :fields="state.fields.filter(f => f.groupable)" :label="t('analytics.grouping')" :disabled="!state.canAddGrouping" />
          <button type="button" :disabled="!state.canAddGrouping || !grouping" @click="state.addGrouping(grouping)">{{ t('analytics.addGrouping') }}</button>
        </section>
        <section>
          <h2>{{ t('analytics.measures') }}</h2><p>{{ t('analytics.count') }}</p>
          <template v-for="(row, index) in state.definition.measures" :key="index">
            <p v-if="state.isHidden(row.path)">{{ t('analytics.hiddenField') }}</p>
            <MeasureRow v-else :model-value="row" :fields="state.fields" :disabled="locked" @update:model-value="state.updateMeasure(index, $event)" @remove="state.removePart('measures', index)" />
          </template>
          <FieldPicker v-model="measure" :fields="state.fields.filter(f => f.aggregatable.length)" :label="t('analytics.measure')" :disabled="!state.canAddMeasure" />
          <button type="button" :disabled="!state.canAddMeasure || !measure" @click="state.addMeasure(measure)">{{ t('analytics.addMeasure') }}</button>
        </section>
        <label>{{ t('analytics.sort') }}<select :aria-label="t('analytics.sort')" v-model="state.definition.sortPath" :disabled="state.isHidden(state.definition.sortPath)"><option value="">{{ t('analytics.none') }}</option><option v-for="path in [...new Set([...state.definition.columns, ...(state.isHidden(state.definition.sortPath) ? [state.definition.sortPath!] : [])])]" :key="path" :value="path">{{ label(path) }}</option></select></label>
        <label>{{ t('analytics.direction') }}<select :aria-label="t('analytics.direction')" v-model="sortDirection" :disabled="state.isHidden(state.definition.sortPath)"><option value="ASC">{{ t('listView.ascending') }}</option><option value="DESC">{{ t('listView.descending') }}</option></select></label>
      </fieldset>
      <form v-if="copyOpen" ref="copyForm" @submit.prevent="save(true)">
        <fieldset :disabled="state.saving">
          <legend>{{ t('analytics.saveAs') }}</legend>
          <label>{{ t('analytics.name') }}<input v-model="copy.label" required maxlength="80" /></label>
          <label>{{ t('analytics.developerName') }}<input v-model="copy.developerName" required maxlength="80" /></label>
          <label>{{ t('analytics.folder') }}<select :aria-label="t('analytics.folder')" v-model="copy.folder"><option value="Private">{{ t('analytics.private') }}</option><option v-if="state.canUsePublic" value="Public">{{ t('analytics.public') }}</option></select></label>
          <button type="submit" :disabled="!state.canCopy || !copy.label.trim() || !copy.developerName.trim()">{{ t('analytics.saveAs') }}</button>
          <button type="button" @click="copyOpen = false">{{ t('analytics.cancel') }}</button>
        </fieldset>
      </form>
      <p v-if="state.hiddenPaths.length">{{ t('analytics.hiddenCopy') }}</p>
      <h2>{{ t('analytics.preview') }}</h2>
      <div :aria-busy="state.previewing">
      <LoadingSpinner v-if="state.previewing" />
      <p v-if="state.previewError" role="alert"><ErrorText :code="state.previewError" /></p>
      <ReportTable v-if="state.result && !state.previewing" :result="state.result" :fields="state.fields" :measures="state.definition.measures ?? []" :locale="locale" :currency="currency" />
      </div>
    </template>
  </section>
  <template #footer>
    <button type="button" :disabled="state.saving" @click="discard">{{ t('analytics.cancel') }}</button>
    <button type="button" :disabled="!state.canCopy" @click="openCopy">{{ t('analytics.saveAs') }}</button>
    <button type="button" class="p-primary" :disabled="!state.canSave" @click="save()">{{ t('analytics.save') }}</button>
  </template>
  </AppModal>
</template>
<style scoped>
label { display: grid; gap: .25rem; margin-block: .5rem; }
fieldset { border: 1px solid var(--p-hair); padding: 1rem; }
section section { margin-block: 1rem; }
li { margin-block: .5rem; }
button { margin-inline-end: .5rem; }
</style>
