<script setup lang="ts">
// Setup → External Services (Plan 105): the registrations in the order the server answers. A name opens its detail,
// a full-page modal with its own address; New External Service and New HTTP Callout open their editors the same way
// (docs/ui-ux.md). Delete asks first in a modal; the list reloads when a modal closes.
import { reactive, ref } from 'vue';
import { t } from '../i18n';
import { onModalClosed } from '../app/route-modal.ts';
import LoadingSpinner from '../app/LoadingSpinner.vue';
import RequestError from '../app/RequestError.vue';
import ServiceDeleteModal from './ServiceDeleteModal.vue';
import { ServiceListState, externalServicesApi, valueLabel, type ExternalServicesApi } from './external-services-api.ts';
const props = defineProps<{ api?: ExternalServicesApi }>();
const api = props.api ?? externalServicesApi();
const state = reactive(new ServiceListState(api, t)) as ServiceListState;
void state.load();
onModalClosed(() => { void state.load(true); });
const confirmDelete = ref<InstanceType<typeof ServiceDeleteModal>>();
const enc = encodeURIComponent;
function askDelete(name: string) { confirmDelete.value?.open(name); }
function deleted(name: string) { state.rows = state.rows.filter(r => r.name !== name); void state.load(true); }
</script>
<template>
  <section :aria-busy="state.loading">
    <nav :aria-label="t('setup.breadcrumb')"><RouterLink to="/setup">{{ t('setup.title') }}</RouterLink> › {{ t('setup.externalServices.title') }}</nav>
    <div class="bar">
      <h1 tabindex="-1">{{ t('setup.externalServices.title') }}</h1>
      <div class="actions">
        <RouterLink class="p-primary" to="/setup/external-services/new-service" data-new="service">{{ t('setup.externalServices.newService') }}</RouterLink>
        <RouterLink class="p-primary" to="/setup/http-callouts/new" data-new="callout">{{ t('setup.externalServices.newCallout') }}</RouterLink>
      </div>
    </div>
    <p>{{ t('setup.externalServices.hint') }}</p>
    <p v-if="state.error" class="p-error" role="alert"><RequestError :code="state.error" bare />
      <button type="button" @click="state.load()">{{ t('app.retry') }}</button></p>
    <LoadingSpinner v-if="state.loading && !state.rows.length" />
    <div v-else-if="state.rows.length" class="p-table-wrap">
      <table>
        <caption class="p-sr-only">{{ t('setup.externalServices.title') }}</caption>
        <thead><tr>
          <th scope="col">{{ t('setup.externalServices.name') }}</th><th scope="col">{{ t('setup.externalServices.label') }}</th>
          <th scope="col">{{ t('setup.externalServices.namedCredential') }}</th><th scope="col">{{ t('setup.externalServices.sourceVersion') }}</th>
          <th scope="col">{{ t('setup.externalServices.activeOperations') }}</th><th scope="col">{{ t('setup.externalServices.statusLabel') }}</th>
          <th scope="col">{{ t('setup.externalServices.actions') }}</th>
        </tr></thead>
        <tbody><tr v-for="s in state.rows" :key="s.name" :data-service="s.name">
          <th scope="row"><RouterLink :to="`/setup/external-services/${enc(s.name)}`"><bdi>{{ s.name }}</bdi></RouterLink></th>
          <td><bdi>{{ s.label }}</bdi></td>
          <td><bdi>{{ s.namedCredential }}</bdi></td>
          <td><bdi dir="ltr">{{ s.sourceVersion }}</bdi></td>
          <td>{{ s.activeOperations }}</td>
          <td>{{ valueLabel(t, 'status', s.status) }}</td>
          <td><button type="button" :aria-label="t('setup.externalServices.deleteNamed', { name: s.name })" @click="askDelete(s.name)">{{ t('setup.externalServices.delete') }}</button></td>
        </tr></tbody>
      </table>
    </div>
    <p v-else-if="!state.loading && !state.error" role="status">{{ t('setup.externalServices.none') }}</p>
    <LoadingSpinner v-if="state.loading && state.rows.length" inline />
    <ServiceDeleteModal ref="confirmDelete" :api="api" @deleted="deleted" />
  </section>
</template>
<style scoped>
th, td { text-align: start; }
th[scope="row"] { font-weight: normal; }
.bar { display: flex; align-items: center; justify-content: space-between; gap: 1rem; flex-wrap: wrap; }
.actions { display: flex; gap: .5rem; flex-wrap: wrap; }
</style>
