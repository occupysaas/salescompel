<script setup lang="ts">
import { computed } from 'vue';
import { t } from '../i18n';
import FieldPicker from './FieldPicker.vue';
import { granularities } from './builder-state.ts';
import type { Grouping, ReportField } from './api.ts';
const props = defineProps<{ modelValue: Grouping; field?: ReportField; fields?: ReportField[]; disabled: boolean }>();
const emit = defineEmits<{ 'update:modelValue': [grouping: Grouping]; remove: [] }>();
const dates = computed(() => granularities(props.field));
function select(path: string) {
  const field = props.fields?.find(f => f.path === path);
  if (field) emit('update:modelValue', { path, order: props.modelValue.order, ...(granularities(field).length ? { dateGranularity: 'Day' } : {}) });
}
</script>
<template>
  <fieldset :disabled="disabled">
    <legend>{{ t('analytics.grouping') }}</legend>
    <FieldPicker v-if="fields" :fields="fields.filter(f => f.groupable)" :model-value="modelValue.path" :label="t('listView.field')" :disabled="disabled" @update:model-value="select" />
    <label>{{ t('analytics.direction') }}<select :aria-label="t('analytics.direction')" :value="modelValue.order" @change="emit('update:modelValue', { ...modelValue, order: ($event.target as HTMLSelectElement).value as 'ASC' | 'DESC' })"><option value="ASC">{{ t('listView.ascending') }}</option><option value="DESC">{{ t('listView.descending') }}</option></select></label>
    <label v-if="dates.length">{{ t('analytics.granularity') }}<select :aria-label="t('analytics.granularity')" :value="modelValue.dateGranularity" @change="emit('update:modelValue', { ...modelValue, dateGranularity: ($event.target as HTMLSelectElement).value })"><option v-for="date in dates" :key="date" :value="date">{{ t(`analytics.${date}`) }}</option></select></label>
    <button type="button" @click="emit('remove')">{{ t('analytics.remove') }}</button>
  </fieldset>
</template>
<style scoped>
fieldset { display: flex; flex-wrap: wrap; gap: .75rem; align-items: end; }
label { display: grid; gap: .25rem; }
</style>
