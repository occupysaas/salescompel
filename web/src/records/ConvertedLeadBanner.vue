<script setup lang="ts">
import { t } from '../i18n';
defineProps<{ accountId?: unknown; contactId?: unknown; opportunityId?: unknown }>();
</script>
<template>
  <section class="p-panel" role="status" :aria-label="t('lead.converted')">
    <h3>{{ t('lead.converted') }}</h3>
    <ul>
      <li v-if="accountId"><RouterLink :to="`/r/Account/${encodeURIComponent(String(accountId))}`">{{ t('lead.account') }}</RouterLink></li>
      <li v-if="contactId"><RouterLink :to="`/r/Contact/${encodeURIComponent(String(contactId))}`">{{ t('lead.contact') }}</RouterLink></li>
      <li v-if="opportunityId"><RouterLink :to="`/r/Opportunity/${encodeURIComponent(String(opportunityId))}`">{{ t('lead.opportunity') }}</RouterLink></li>
    </ul>
  </section>
</template>
