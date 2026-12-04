<script setup lang="ts">
import { t } from '../i18n';
import { formatMeasure, groupLabel } from './format.ts';
import type { ComponentRow } from './api.ts';
withDefaults(defineProps<{ rows: ComponentRow[]; more: number; locale: string; type?: string; currency?: string }>(), { type: 'double', currency: 'USD' });
</script>
<template>
  <table><caption class="p-sr-only">{{ t('analytics.results') }}</caption>
    <thead><tr><th scope="col">{{ t('analytics.grouping') }}</th><th scope="col">{{ t('analytics.value') }}</th></tr></thead>
    <tbody><tr v-for="(row, i) in rows" :key="i"><th scope="row"><bdi>{{ groupLabel(row.label) }}</bdi></th><td><bdi>{{ formatMeasure(row.value, type, locale, currency) }}</bdi></td></tr></tbody>
  </table>
  <p v-if="!rows.length">{{ t('analytics.empty') }}</p>
  <p v-if="more">{{ t('analytics.more', { count: more }) }}</p>
</template>
<style scoped>
th, td { text-align: start; overflow-wrap: anywhere; }
td { text-align: end; font-variant-numeric: tabular-nums; }
table { inline-size: 100%; }
</style>
