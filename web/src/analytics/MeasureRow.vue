<script setup lang="ts">
import { computed } from 'vue';
import { t } from '../i18n';
import FieldPicker from './FieldPicker.vue';
import type { Measure, ReportField } from './api.ts';
const props = defineProps<{ modelValue: Measure; fields: ReportField[]; disabled: boolean }>();
const emit = defineEmits<{ 'update:modelValue': [measure: Measure]; remove: [] }>();
const field = computed(() => props.fields.find(f => f.path === props.modelValue.path));
function select(path: string) {
  const field = props.fields.find(f => f.path === path);
  if (field?.aggregatable.length) emit('update:modelValue', { path, function: field.aggregatable[0] as Measure['function'] });
}
</script>
<template>
  <fieldset :disabled="disabled">
    <legend>{{ t('analytics.measure') }}</legend>
    <FieldPicker :fields="fields.filter(f => f.aggregatable.length)" :model-value="modelValue.path" :label="t('listView.field')" :disabled="disabled" @update:model-value="select" />
    <label>{{ t('analytics.function') }}<select :aria-label="t('analytics.function')" :value="modelValue.function" @change="emit('update:modelValue', { ...modelValue, function: ($event.target as HTMLSelectElement).value as Measure['function'] })"><option v-for="fn in field?.aggregatable ?? []" :key="fn" :value="fn">{{ t(`analytics.${fn}`) }}</option></select></label>
    <button type="button" @click="emit('remove')">{{ t('analytics.remove') }}</button>
  </fieldset>
</template>
<style scoped>
fieldset { display: flex; flex-wrap: wrap; gap: .75rem; align-items: end; }
label { display: grid; gap: .25rem; }
</style>
