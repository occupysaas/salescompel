<script setup lang="ts">
// One External Service registration: a full-page modal over Setup → External Services (docs/ui-ux.md). It lists the
// operations, each with an active switch (saved at once; the update rules may refuse it), their inputs and outputs,
// the types, and the conversion notes and warnings, and downloads the original and the 3.2 document. Edit opens the
// matching editor over it; Delete asks first. It closes from its X, Escape or the footer's Close.
import { computed, ref, useId, watch } from 'vue';
import { useRouter } from 'vue-router';
import { t } from '../i18n';
import { ApiError } from '../api.ts';
import { onModalClosed, useRouteModal } from '../app/route-modal.ts';
import AppModal from '../app/AppModal.vue';
import LoadingSpinner from '../app/LoadingSpinner.vue';
import RequestError from '../app/RequestError.vue';
import ServiceIssues from './ServiceIssues.vue';
import ServiceDeleteModal from './ServiceDeleteModal.vue';
import {
  editPath, externalServicesApi, issueRows, saveBlob, serviceFailure, valueLabel, type ExternalServicesApi, type ServiceDetail,
} from './external-services-api.ts';
const props = defineProps<{ name: string; api?: ExternalServicesApi }>();
const api = props.api ?? externalServicesApi();
const id = useId();
const router = useRouter();
const { close, closeToPage } = useRouteModal();
const detail = ref<ServiceDetail | null>(null);
const loading = ref(false), loadError = ref(''), notFound = ref(false), busy = ref(false), actionError = ref('');
// Bumped after a refused switch, so each checkbox shows the stored state again.
const drawn = ref(0);
const confirmDelete = ref<InstanceType<typeof ServiceDeleteModal>>();
let version = 0;
async function load(refresh = false) {
  const v = ++version;
  if (!refresh) detail.value = null;
  loading.value = true; loadError.value = ''; notFound.value = false;
  try { const d = await api.get(props.name); if (v === version) detail.value = d; }
  catch (e) {
    if (v !== version) return;
    detail.value = null;
    if (e instanceof ApiError && e.status === 404) notFound.value = true;
    else loadError.value = serviceFailure(e, t);
  } finally { if (v === version) loading.value = false; }
}
watch(() => props.name, () => { actionError.value = ''; void load(); }, { immediate: true });
onModalClosed(() => { if (!loading.value) void load(true); });
const title = computed(() => notFound.value ? t('app.notFound') : t('setup.externalServices.detailTitle'));
const yesNo = (v: boolean) => t(v ? 'setup.externalServices.yes' : 'setup.externalServices.no');
async function setActive(name: string, active: boolean) {
  const d = detail.value;
  if (!d || busy.value) return;
  busy.value = true; actionError.value = '';
  try {
    const operations = d.operations.map(o => ({ name: o.name, active: o.name === name ? active : o.active }));
    detail.value = await api.update(d.name, { operations });
  } catch (e) { actionError.value = serviceFailure(e, t); drawn.value++; }
  finally { busy.value = false; }
}
async function download(which: 'source' | 'document') {
  const d = detail.value;
  if (!d) return;
  actionError.value = '';
  const ext = which === 'source' && d.sourceFormat === 'yaml' ? 'yaml' : 'json';
  try { saveBlob(await api.download(d.name, which), `${d.name}.${ext}`); }
  catch (e) { actionError.value = serviceFailure(e, t); }
}
function edit() { if (detail.value) void router.push(editPath(detail.value)); }
function askDelete() { actionError.value = ''; confirmDelete.value?.open(detail.value?.name ?? props.name); }
async function deleted() { await closeToPage({ focusPage: true }); }
const checked = (event: Event) => (event.target as HTMLInputElement).checked;
</script>
<template>
  <AppModal size="full" :title="title" :title-detail="notFound ? undefined : props.name" :busy="busy" :error="actionError" open-on-mount @close="close()">
    <section :aria-busy="loading">
      <p v-if="loadError" role="alert" class="p-error"><RequestError :code="loadError" bare />
        <button type="button" @click="load()">{{ t('app.retry') }}</button></p>
      <template v-else-if="notFound"><p>{{ t('app.notFoundHint') }}</p><RouterLink to="/">{{ t('app.home') }}</RouterLink></template>
      <LoadingSpinner v-else-if="loading && !detail" />
      <template v-else-if="detail">
        <dl class="facts">
          <dt>{{ t('setup.externalServices.label') }}</dt><dd><bdi>{{ detail.label }}</bdi></dd>
          <dt>{{ t('setup.externalServices.description') }}</dt><dd><bdi>{{ detail.description }}</bdi></dd>
          <dt>{{ t('setup.externalServices.namedCredential') }}</dt><dd><bdi>{{ detail.namedCredential }}</bdi></dd>
          <dt>{{ t('setup.externalServices.providerLabel') }}</dt><dd>{{ valueLabel(t, 'provider', detail.providerType) }}</dd>
          <dt>{{ t('setup.externalServices.statusLabel') }}</dt><dd>{{ valueLabel(t, 'status', detail.status) }}</dd>
          <dt>{{ t('setup.externalServices.sourceVersion') }}</dt><dd><bdi dir="ltr">{{ detail.sourceVersion }}</bdi> (<bdi dir="ltr">{{ detail.sourceFormat }}</bdi>)</dd>
          <dt>{{ t('setup.externalServices.activeOperations') }}</dt><dd>{{ detail.activeOperations }}</dd>
        </dl>
        <p class="downloads">
          <button type="button" data-download="source" @click="download('source')">{{ t('setup.externalServices.downloadSource') }}</button>
          <button type="button" data-download="document" @click="download('document')">{{ t('setup.externalServices.downloadDocument') }}</button>
        </p>
        <h3>{{ t('setup.externalServices.operations') }}</h3>
        <p v-if="!detail.operations.length">{{ t('setup.externalServices.noOperations') }}</p>
        <section v-for="(op, i) in detail.operations" :key="op.name" class="operation" :data-operation="op.name">
          <h4><bdi dir="ltr">{{ op.name }}</bdi></h4>
          <p v-if="op.method || op.path"><bdi dir="ltr">{{ op.method }} {{ op.path }}</bdi></p>
          <div class="switch">
            <input :id="`${id}-op${i}`" :key="`${op.name}-${drawn}`" type="checkbox" role="switch" :checked="op.active" :disabled="busy"
              @change="setActive(op.name, checked($event))" />
            <label :for="`${id}-op${i}`">{{ t('setup.externalServices.activeOf', { name: op.name }) }}</label>
          </div>
          <div v-if="op.inputs.length" class="p-table-wrap">
            <table data-inputs>
              <caption>{{ t('setup.externalServices.inputs') }}</caption>
              <thead><tr><th scope="col">{{ t('setup.externalServices.name') }}</th><th scope="col">{{ t('setup.externalServices.flowName') }}</th>
                <th scope="col">{{ t('setup.externalServices.in') }}</th><th scope="col">{{ t('setup.externalServices.type') }}</th>
                <th scope="col">{{ t('setup.externalServices.required') }}</th></tr></thead>
              <tbody><tr v-for="input in op.inputs" :key="input.flowName || input.name">
                <th scope="row"><bdi dir="ltr">{{ input.name }}</bdi></th><td><bdi dir="ltr">{{ input.flowName }}</bdi></td>
                <td><bdi dir="ltr">{{ input.in }}</bdi></td><td><bdi dir="ltr">{{ input.type }}</bdi></td><td>{{ yesNo(input.required) }}</td>
              </tr></tbody>
            </table>
          </div>
          <p v-else>{{ t('setup.externalServices.noInputs') }}</p>
          <div v-if="op.outputs.length" class="p-table-wrap">
            <table data-outputs>
              <caption>{{ t('setup.externalServices.outputs') }}</caption>
              <thead><tr><th scope="col">{{ t('setup.externalServices.name') }}</th><th scope="col">{{ t('setup.externalServices.type') }}</th></tr></thead>
              <tbody><tr v-for="output in op.outputs" :key="output.name">
                <th scope="row"><bdi dir="ltr">{{ output.name }}</bdi></th><td><bdi dir="ltr">{{ output.type }}</bdi></td>
              </tr></tbody>
            </table>
          </div>
          <p v-else>{{ t('setup.externalServices.noOutputs') }}</p>
        </section>
        <h3>{{ t('setup.externalServices.types') }}</h3>
        <p v-if="!detail.types.length">{{ t('setup.externalServices.noTypes') }}</p>
        <div v-for="type in detail.types" :key="type.name" class="p-table-wrap" :data-type="type.name">
          <table>
            <caption><bdi dir="ltr">{{ type.name }}</bdi><template v-if="type.mapType">{{ ' — ' }}{{ t('setup.externalServices.mapType') }} <bdi dir="ltr">{{ type.mapType }}</bdi></template></caption>
            <thead><tr><th scope="col">{{ t('setup.externalServices.name') }}</th><th scope="col">{{ t('setup.externalServices.flowName') }}</th>
              <th scope="col">{{ t('setup.externalServices.type') }}</th><th scope="col">{{ t('setup.externalServices.required') }}</th></tr></thead>
            <tbody><tr v-for="f in type.fields" :key="f.flowName || f.name">
              <th scope="row"><bdi dir="ltr">{{ f.name }}</bdi></th><td><bdi dir="ltr">{{ f.flowName }}</bdi></td>
              <td><bdi dir="ltr">{{ f.type }}</bdi></td><td>{{ yesNo(f.required) }}</td>
            </tr></tbody>
          </table>
        </div>
        <ServiceIssues :title="t('setup.externalServices.warnings')" :items="issueRows(detail.warnings)" kind="warnings" />
        <ServiceIssues :title="t('setup.externalServices.notes')" :items="issueRows(detail.notes)" kind="notes" />
      </template>
    </section>
    <template #footer>
      <button v-if="detail" type="button" class="p-danger delete" :disabled="busy" @click="askDelete">{{ t('setup.externalServices.delete') }}</button>
      <button v-if="detail" type="button" :disabled="busy" @click="edit">{{ t('setup.externalServices.edit') }}</button>
      <button type="button" :disabled="busy" @click="close()">{{ t('action.close') }}</button>
    </template>
  </AppModal>
  <ServiceDeleteModal ref="confirmDelete" :api="api" @deleted="deleted" />
</template>
<style scoped>
th, td { text-align: start; }
th[scope="row"] { font-weight: normal; }
.facts { display: grid; grid-template-columns: max-content 1fr; gap: .25rem 1rem; margin: 0 0 1rem; }
.facts dt { font-weight: 600; }
.facts dd { margin: 0; }
.downloads { display: flex; gap: .5rem; flex-wrap: wrap; }
.operation { border-block-start: 1px solid var(--p-hair, currentColor); padding-block: .5rem; }
.switch label { margin-inline-start: .35rem; }
.delete { margin-inline-end: auto; }
caption { text-align: start; font-weight: 600; }
</style>
