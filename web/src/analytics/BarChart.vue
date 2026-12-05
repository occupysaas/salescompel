<script setup lang="ts">
import { computed } from 'vue';
import { t } from '../i18n';
import { formatMeasure, groupLabel } from './format.ts';
import { barLayout } from './dashboard-state.ts';
import type { ComponentRow } from './api.ts';
const props = withDefaults(defineProps<{ rows: ComponentRow[]; locale: string; type?: string; currency?: string; rtl?: boolean }>(), { type: 'double', currency: 'USD', rtl: false });
const layout = computed(() => barLayout(props.rows, props.rtl));
const formatted = (row: ComponentRow) => formatMeasure(row.value, props.type, props.locale, props.currency);
const summary = computed(() => `${t('analytics.barChart')}: ${props.rows.map(row => `${groupLabel(row.label)}: ${formatted(row)}`).join('; ') || t('analytics.empty')}`);
</script>
<template>
  <svg role="img" :aria-label="summary" :viewBox="`0 0 600 ${Math.max(rows.length, 1) * 58}`" width="100%" :direction="rtl ? 'rtl' : 'ltr'">
    <title>{{ summary }}</title>
    <line :x1="30 + layout.axis * 5.4" :x2="30 + layout.axis * 5.4" y1="0" :y2="rows.length * 58" class="axis" />
    <g v-for="(row, i) in rows" :key="i">
      <text :x="rtl ? 570 : 30" :y="i * 58 + 15" text-anchor="start">{{ groupLabel(row.label) }}: {{ formatted(row) }}</text>
      <rect :x="30 + layout.bars[i]!.x * 5.4" :y="i * 58 + 23" :width="layout.bars[i]!.width * 5.4" height="22" />
    </g>
    <text v-if="!rows.length" x="30" y="20">{{ t('analytics.empty') }}</text>
  </svg>
</template>
<style scoped>
rect { fill: var(--p-accent); }
text { fill: var(--p-ink); font-size: 14px; }
.axis { stroke: var(--p-muted); }
</style>
