<script setup lang="ts">
// Setup → Assignment rules: every stored Lead assignment rule, whether it is active, whether its deployed file
// declares it active, and how many entries it has. A rule opens in a full-page modal.
import { reactive, onBeforeUnmount } from 'vue';
import { t } from '../i18n';
import { AssignmentRuleListState } from './assignment-rule-state.ts';
import { onModalClosed } from '../app/route-modal.ts';
import LoadingSpinner from '../app/LoadingSpinner.vue';
import RequestError from '../app/RequestError.vue';
const props = defineProps<{ state?: AssignmentRuleListState }>();
const state = reactive(props.state ?? new AssignmentRuleListState(t));
if (!props.state) void state.load();
onModalClosed(() => { void state.load(true); });
onBeforeUnmount(() => state.cancel());
const yesNo = (value: boolean) => t(value ? 'setup.yes' : 'setup.no');
</script>
<template>
  <section :aria-busy="state.loading">
    <nav :aria-label="t('setup.breadcrumb')"><RouterLink to="/setup">{{ t('setup.title') }}</RouterLink> › {{ t('setup.assignmentRules.title') }}</nav>
    <h1 tabindex="-1">{{ t('setup.assignmentRules.title') }}</h1>
    <p>{{ t('setup.assignmentRules.hint') }}</p>
    <p v-if="state.error" class="p-error" role="alert"><RequestError :code="state.error" bare />
      <button type="button" @click="state.load()">{{ t('app.retry') }}</button>
    </p>
    <LoadingSpinner v-if="state.loading && !state.rules.length" />
    <div v-else-if="state.rules.length" class="p-table-wrap">
      <table>
        <caption>{{ t('setup.assignmentRules.title') }}</caption>
        <thead><tr>
          <th scope="col">{{ t('setup.assignmentRules.name') }}</th><th scope="col">{{ t('setup.assignmentRules.active') }}</th>
          <th scope="col">{{ t('setup.assignmentRules.declared') }}</th><th scope="col">{{ t('setup.assignmentRules.entries') }}</th>
        </tr></thead>
        <tbody><tr v-for="rule in state.rules" :key="rule.id">
          <th scope="row"><RouterLink :to="`/setup/assignment-rules/${encodeURIComponent(rule.id)}`"><bdi>{{ rule.name || rule.id }}</bdi></RouterLink></th>
          <td>{{ yesNo(rule.active) }}</td>
          <td>{{ yesNo(rule.declaredActive) }}</td>
          <td>{{ rule.entries }}</td>
        </tr></tbody>
      </table>
    </div>
    <p v-else-if="!state.loading && !state.error" role="status">{{ t('setup.assignmentRules.empty') }}</p>
    <LoadingSpinner v-if="state.loading && state.rules.length" inline />
  </section>
</template>
<style scoped>
th, td { text-align: start; }
th[scope="row"] { font-weight: normal; }
</style>
