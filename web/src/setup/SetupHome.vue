<script setup lang="ts">
// Setup's start page: links to Flows, to failed flow interviews, to Workflow rules, to Outbound messages, to Assignment rules,
// to Territories, to Email access, to Named Credentials and to External Services, and pick an object to manage its validation rules or its formula fields.
import { t } from '../i18n';
import { objects, catalogLoading } from '../app/catalog';
import LoadingSpinner from '../app/LoadingSpinner.vue';
</script>
<template>
  <section class="p-panel">
    <h1 tabindex="-1">{{ t('setup.title') }}</h1>
    <p><RouterLink to="/setup/flows">{{ t('setup.flows.title') }}</RouterLink></p>
    <p class="hint">{{ t('setup.flows.homeHint') }}</p>
    <p><RouterLink to="/setup/flow-failures">{{ t('setup.flowFailures.title') }}</RouterLink></p>
    <p class="hint">{{ t('setup.flowFailures.homeHint') }}</p>
    <p><RouterLink to="/setup/workflow-rules">{{ t('setup.workflow.title') }}</RouterLink></p>
    <p class="hint">{{ t('setup.workflow.homeHint') }}</p>
    <p><RouterLink to="/setup/outbound-messages">{{ t('setup.outbound.title') }}</RouterLink></p>
    <p class="hint">{{ t('setup.outbound.homeHint') }}</p>
    <p><RouterLink to="/setup/assignment-rules">{{ t('setup.assignmentRules.title') }}</RouterLink></p>
    <p class="hint">{{ t('setup.assignmentRules.homeHint') }}</p>
    <p><RouterLink to="/setup/territories">{{ t('setup.territories.title') }}</RouterLink></p>
    <p class="hint">{{ t('setup.territories.homeHint') }}</p>
    <p><RouterLink to="/setup/email-deliverability">{{ t('setup.emailDeliverability.title') }}</RouterLink></p>
    <p class="hint">{{ t('setup.emailDeliverability.homeHint') }}</p>
    <p><RouterLink to="/setup/named-credentials">{{ t('setup.credentials.title') }}</RouterLink></p>
    <p class="hint">{{ t('setup.credentials.homeHint') }}</p>
    <p><RouterLink to="/setup/external-services">{{ t('setup.externalServices.title') }}</RouterLink></p>
    <p class="hint">{{ t('setup.externalServices.homeHint') }}</p>
    <p>{{ t('setup.chooseObject') }}</p>
    <div :aria-busy="catalogLoading">
      <LoadingSpinner v-if="catalogLoading" />
      <div v-else class="p-table-wrap">
        <table>
          <caption>{{ t('app.objects') }}</caption>
          <thead><tr>
            <th scope="col">{{ t('setup.object') }}</th><th scope="col">{{ t('setup.rulesTitle') }}</th><th scope="col">{{ t('setup.fieldsTitle') }}</th>
          </tr></thead>
          <tbody><tr v-for="object in objects" :key="object.name">
            <th scope="row"><bdi>{{ object.label }}</bdi></th>
            <td><RouterLink :to="`/setup/objects/${encodeURIComponent(object.name)}/validation-rules`" :aria-label="t('setup.rulesOf', { object: object.label })">{{ t('setup.rulesTitle') }}</RouterLink></td>
            <td><RouterLink :to="`/setup/objects/${encodeURIComponent(object.name)}/formula-fields`" :aria-label="t('setup.fieldsOf', { object: object.label })">{{ t('setup.fieldsTitle') }}</RouterLink></td>
          </tr></tbody>
        </table>
      </div>
    </div>
  </section>
</template>
<style scoped>
th, td { text-align: start; }
.hint { margin-block-start: 0; color: var(--p-muted); font-size: .875rem; }
</style>
