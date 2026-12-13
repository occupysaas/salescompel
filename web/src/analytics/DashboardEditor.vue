<script setup lang="ts">
import RequestError from '../app/RequestError.vue';
import { computed, onBeforeUnmount, reactive, ref, useId, watch } from 'vue';
import { useRouter } from 'vue-router';
import { useRouteModal } from '../app/route-modal.ts';
import { useModalLeaveGuard } from '../app/modal-leave-guard.ts';
import AppModal from '../app/AppModal.vue';
import { t } from '../i18n';
import { DashboardEditorState } from './dashboard-state.ts';
import type { DashboardComponent } from './api.ts';
import LoadingSpinner from '../app/LoadingSpinner.vue';
const props = defineProps<{ id?: string; state?: DashboardEditorState }>();
const state = reactive(props.state ?? new DashboardEditorState());
const router = useRouter();
const { close } = useRouteModal();
const modal = ref<InstanceType<typeof AppModal>>();
const formId = useId();
const { discard, closed } = useModalLeaveGuard({ requestClose: async () => await modal.value?.requestClose() ?? false, dirty: () => state.dirty, close });
const locked = computed(() => state.loading || state.saving || !(state.id ? state.canEdit : state.canCreate));
const source = (c: DashboardComponent) => state.reports.find(r => r.id === c.reportId);
const reports = (c: DashboardComponent) => state.reports.filter(r => c.type === 'Metric' || r.definition.format === 'Summary');
function setType(c: DashboardComponent) { if (source(c) && !reports(c).some(r => r.id === c.reportId)) { c.reportId = ''; c.measure = -1; } }
watch(() => props.id, id => { if (!props.state) void state.load(id); }, { immediate: true });
onBeforeUnmount(() => state.cancel());
async function save() { const id = await state.save(); if (id) void router.push(`/analytics/dashboards/${encodeURIComponent(id)}`); }
</script>
<template>
  <AppModal ref="modal" size="full" :title="t('analytics.dashboardEditor')" :dirty="state.dirty" :busy="state.saving" open-on-mount @close="closed">
  <section :aria-busy="state.loading || state.saving">
    <p v-if="state.error" role="alert"><RequestError :code="state.error" bare /><button type="button" @click="state.load(id)">{{ t('app.retry') }}</button></p>
    <LoadingSpinner v-if="state.loading" />
    <form v-else :id="formId" @submit.prevent="save">
      <fieldset :disabled="locked">
        <legend>{{ t('analytics.definition') }}</legend>
        <label>{{ t('analytics.name') }}<input v-model="state.label" required maxlength="80" /></label>
        <label>{{ t('analytics.developerName') }}<input v-model="state.developerName" required maxlength="80" /></label>
        <label>{{ t('analytics.description') }}<textarea v-model="state.description" /></label>
        <label>{{ t('analytics.folder') }}<select :aria-label="t('analytics.folder')" v-model="state.folder"><option value="Private">{{ t('analytics.private') }}</option><option v-if="state.canUsePublic" value="Public">{{ t('analytics.public') }}</option></select></label>
        <ol>
          <li v-for="(component, i) in state.components" :key="i">
            <fieldset>
              <legend>{{ t('analytics.component', { count: i + 1 }) }}</legend>
              <label>{{ t('analytics.title') }}<input v-model="component.title" /></label>
              <label>{{ t('analytics.componentType') }}<select :aria-label="t('analytics.componentType')" v-model="component.type" @change="setType(component)"><option value="Metric">{{ t('analytics.metric') }}</option><option value="Table">{{ t('analytics.table') }}</option><option value="BarChart">{{ t('analytics.barChart') }}</option></select></label>
              <label>{{ t('analytics.report') }}<select :aria-label="t('analytics.report')" :value="component.reportId" required @change="state.selectReport(component, ($event.target as HTMLSelectElement).value)">
                <option value="">{{ t('analytics.chooseReport') }}</option>
                <option v-if="component.reportId && !source(component)" :value="component.reportId">{{ t('analytics.unavailableReport') }}</option>
                <option v-for="report in reports(component)" :key="report.id" :value="report.id">{{ report.label }}</option>
              </select></label>
              <label>{{ t('analytics.measure') }}<select :aria-label="t('analytics.measure')" v-model="component.measure"><option :value="-1">{{ t('analytics.count') }}</option>
                <option v-for="(measure, index) in source(component)?.definition.measures ?? []" :key="index" :value="index">{{ t(`analytics.${measure.function}`) }} {{ state.measureLabel(source(component)!, measure.path) }}</option>
              </select></label>
              <label v-if="component.type !== 'Metric'">{{ t('analytics.sort') }}<select :aria-label="t('analytics.sort')" v-model="component.sortDir"><option value="ASC">{{ t('listView.ascending') }}</option><option value="DESC">{{ t('listView.descending') }}</option></select></label>
              <button type="button" :disabled="i === 0" @click="state.move(i, -1)">{{ t('analytics.moveUp') }}</button>
              <button type="button" :disabled="i === state.components.length - 1" @click="state.move(i, 1)">{{ t('analytics.moveDown') }}</button>
              <button type="button" @click="state.remove(i)">{{ t('analytics.remove') }}</button>
            </fieldset>
          </li>
        </ol>
        <button type="button" :disabled="!state.canAdd" @click="state.add()">{{ t('analytics.addComponent') }}</button>
      </fieldset>
    </form>
  </section>
  <template #footer>
    <button type="button" :disabled="state.saving" @click="discard">{{ t('analytics.cancel') }}</button>
    <button type="submit" class="p-primary" :form="formId" :disabled="!state.canSave">{{ t('analytics.save') }}</button>
  </template>
  </AppModal>
</template>
<style scoped>
label { display: grid; gap: .25rem; margin-block: .5rem; }
fieldset { margin-block: 1rem; }
</style>
