<script setup lang="ts">
import { t } from '../i18n';
defineProps<{ textOnly?: boolean }>();
</script>

<template>
  <template v-if="textOnly"> ({{ t('record.personAccount') }})</template>
  <svg v-else role="img" :aria-label="t('record.personAccount')" width="1em" height="1em" viewBox="0 0 16 16" fill="currentColor">
    <title>{{ t('record.personAccount') }}</title>
    <circle cx="8" cy="5" r="3" />
    <path d="M2 15a6 6 0 0 1 12 0Z" />
  </svg>
</template>
