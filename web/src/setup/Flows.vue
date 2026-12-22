<script setup lang="ts">
// Setup → Flows: every stored flow with its type and its active and latest version. A flow opens in a full-page modal.
import { reactive, onBeforeUnmount } from 'vue';
import { t } from '../i18n';
import { FlowListState, flowType } from './flow-state.ts';
import { onModalClosed } from '../app/route-modal.ts';
import LoadingSpinner from '../app/LoadingSpinner.vue';
import RequestError from '../app/RequestError.vue';
const props = defineProps<{ state?: FlowListState }>();
const state = reactive(props.state ?? new FlowListState(t));
if (!props.state) void state.load();
onModalClosed(() => { void state.load(true); });
onBeforeUnmount(() => state.cancel());
</script>
<template>
  <section :aria-busy="state.loading">
    <nav :aria-label="t('setup.breadcrumb')"><RouterLink to="/setup">{{ t('setup.title') }}</RouterLink> › {{ t('setup.flows.title') }}</nav>
    <h1 tabindex="-1">{{ t('setup.flows.title') }}</h1>
    <p>{{ t('setup.flows.hint') }}</p>
    <p v-if="state.error" class="p-error" role="alert"><RequestError :code="state.error" bare />
      <button type="button" @click="state.load()">{{ t('app.retry') }}</button>
    </p>
    <LoadingSpinner v-if="state.loading && !state.flows.length" />
    <div v-else-if="state.flows.length" class="p-table-wrap">
      <table>
        <caption>{{ t('setup.flows.title') }}</caption>
        <thead><tr>
          <th scope="col">{{ t('setup.flows.label') }}</th><th scope="col">{{ t('setup.flows.apiName') }}</th>
          <th scope="col">{{ t('setup.flows.type') }}</th><th scope="col">{{ t('setup.flows.activeVersion') }}</th>
          <th scope="col">{{ t('setup.flows.latestVersion') }}</th>
        </tr></thead>
        <tbody><tr v-for="flow in state.flows" :key="flow.apiName">
          <th scope="row"><RouterLink :to="`/setup/flows/${encodeURIComponent(flow.apiName)}`"><bdi>{{ flow.label || flow.apiName }}</bdi></RouterLink></th>
          <td><bdi dir="ltr">{{ flow.apiName }}</bdi></td>
          <td><bdi>{{ flowType(flow.processType, t) }}</bdi><template v-if="flow.triggerType">{{ ' · ' }}<bdi>{{ flow.triggerType }}</bdi></template></td>
          <td>{{ flow.activeVersion ?? t('setup.flows.none') }}</td>
          <td>{{ flow.latestVersion }}</td>
        </tr></tbody>
      </table>
    </div>
    <p v-else-if="!state.loading && !state.error" role="status">{{ t('setup.flows.empty') }}</p>
    <LoadingSpinner v-if="state.loading && state.flows.length" inline />
  </section>
</template>
<style scoped>
th, td { text-align: start; }
th[scope="row"] { font-weight: normal; }
</style>
