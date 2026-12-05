<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { t } from '../i18n';
import { formatCell, formatMeasure, groupLabel } from './format.ts';
import type { Cell, Column, Group, Measure, Result, Totals } from './api.ts';
const props = withDefaults(defineProps<{
  result: Result; measures?: Measure[]; fields?: Column[]; locale: string; currency?: string;
}>(), { measures: () => [], fields: () => [], currency: 'USD' });
const collapsed = ref(new Set<string>());
watch(() => props.result, () => { collapsed.value = new Set(); });
type TableRow = { kind: 'group' | 'subtotal'; id: string; label: string; depth: number; totals: Totals }
  | { kind: 'detail'; id: string; cells: Cell[] };
const rows = computed(() => {
  const out: TableRow[] = [];
  const details = (cells: Cell[][] | null, prefix: string) => (cells ?? []).forEach((cells, i) => out.push({ kind: 'detail', id: `${prefix}/row/${i}`, cells }));
  function walk(groups: Group[], prefix: string, depth: number) {
    groups.forEach((group, i) => {
      const id = `${prefix}/${i}`;
      const label = groupLabel(group.label.at(-1) ?? '(blank)');
      out.push({ kind: 'group', id, label, depth, totals: group });
      if (!collapsed.value.has(id)) {
        walk(group.groups ?? [], id, depth + 1);
        details(group.rows, id);
      }
      out.push({ kind: 'subtotal', id: `${id}/subtotal`, label, depth, totals: group });
    });
  }
  walk(props.result.groups ?? [], 'group', 0);
  details(props.result.rows, 'root');
  return out;
});
const detailColumns = computed(() => Math.max(props.result.columns.length, 1));
const totalColumns = computed(() => detailColumns.value + 1 + props.measures.length);
function toggle(id: string) {
  const next = new Set(collapsed.value);
  if (next.has(id)) next.delete(id); else next.add(id);
  collapsed.value = next;
}
function measureField(measure: Measure) {
  return props.fields.find(f => f.path === measure.path) ?? props.result.columns.find(c => c.path === measure.path);
}
function measureText(value: string | null, measure: Measure) {
  return formatMeasure(value, measureField(measure)?.type ?? 'double', props.locale, props.currency);
}
const countText = (totals: Totals) => formatMeasure(String(totals.count), 'int', props.locale);
</script>
<template>
  <section>
    <p v-if="result.hiddenColumns?.length" role="status">{{ t('analytics.hiddenColumns') }}</p>
    <p v-if="result.truncated" role="status">{{ t('analytics.truncated') }}</p>
    <div class="p-table-wrap">
      <table>
        <caption>{{ t('analytics.results') }}</caption>
        <thead><tr>
          <th v-for="column in result.columns" :key="column.path" scope="col"><bdi>{{ column.label }}</bdi></th>
          <th v-if="!result.columns.length" scope="col">{{ t('analytics.results') }}</th>
          <th scope="col" class="numeric">{{ t('analytics.count') }}</th>
          <th v-for="(measure, i) in measures" :key="i" scope="col" class="numeric">{{ t(`analytics.${measure.function}`) }} <bdi>{{ measureField(measure)?.label ?? measure.path }}</bdi></th>
        </tr></thead>
        <tbody>
          <tr v-for="row in rows" :key="row.id" :class="row.kind">
            <th v-if="row.kind === 'group'" :colspan="totalColumns" scope="row" :style="{ paddingInlineStart: `${row.depth + 1}rem` }">
              <button :aria-expanded="!collapsed.has(row.id)" @click="toggle(row.id)"><bdi>{{ row.label }}</bdi></button>
            </th>
            <template v-else-if="row.kind === 'subtotal'">
              <th scope="row" :colspan="detailColumns">{{ t('analytics.subtotal') }}: <bdi>{{ row.label }}</bdi></th>
              <td class="numeric"><bdi>{{ countText(row.totals) }}</bdi></td>
              <td v-for="(measure, i) in measures" :key="i" class="numeric"><bdi>{{ measureText(row.totals.measures[i] ?? null, measure) }}</bdi></td>
            </template>
            <template v-else-if="row.kind === 'detail'">
              <td v-for="(column, i) in result.columns" :key="column.path" :class="{ numeric: ['int', 'double', 'currency', 'percent'].includes(column.type) }"><bdi>{{ formatCell(row.cells[i], column.type, locale, currency) }}</bdi></td>
              <td v-if="!result.columns.length"></td>
              <td :colspan="1 + measures.length"></td>
            </template>
          </tr>
        </tbody>
        <tfoot><tr>
          <th scope="row" :colspan="detailColumns">{{ t('analytics.grandTotal') }}</th>
          <td class="numeric"><bdi>{{ countText(result.total) }}</bdi></td>
          <td v-for="(measure, i) in measures" :key="i" class="numeric"><bdi>{{ measureText(result.total.measures[i] ?? null, measure) }}</bdi></td>
        </tr></tfoot>
      </table>
    </div>
    <p v-if="result.total.count === 0" role="status">{{ t('analytics.empty') }}</p>
  </section>
</template>
<style scoped>
th, td { text-align: start; }
.numeric { text-align: end; font-variant-numeric: tabular-nums; }
.group th, .subtotal th, tfoot th { font-weight: bold; }
button { font: inherit; }
</style>
