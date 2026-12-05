<script setup lang="ts">
import { computed, ref } from 'vue';
import { t } from '../i18n';
import type { ReportField } from './api.ts';
const props = defineProps<{ fields: ReportField[]; modelValue: string; label: string; disabled?: boolean }>();
const emit = defineEmits<{ 'update:modelValue': [path: string] }>();
const query = ref('');
const groups = computed(() => {
  const out = new Map<string, ReportField[]>();
  for (const field of props.fields) {
    if (!`${field.label} ${field.path}`.toLocaleLowerCase().includes(query.value.toLocaleLowerCase()) && field.path !== props.modelValue) continue;
    const prefix = field.path.split('.').slice(0, -1).join('.');
    const items = out.get(prefix) ?? []; items.push(field); out.set(prefix, items);
  }
  return [...out].map(([prefix, fields]) => ({ prefix, fields }));
});
function groupLabel(prefix: string) {
  return prefix.split('.').map((part, index, parts) => props.fields.find(f => f.children && f.path === [...parts.slice(0, index), `${part}Id`].join('.'))?.label ?? part).join(' › ');
}
</script>
<template>
  <div class="field-picker">
    <label>{{ t('analytics.findField', { part: label }) }}<input v-model="query" type="search" :disabled="disabled" /></label>
    <label>{{ label }}
      <select :aria-label="label" :value="modelValue" :disabled="disabled" @change="emit('update:modelValue', ($event.target as HTMLSelectElement).value)">
        <option value="">{{ t('analytics.chooseField') }}</option>
        <template v-for="group in groups" :key="group.prefix">
          <optgroup v-if="group.prefix" :label="groupLabel(group.prefix)">
            <option v-for="field in group.fields" :key="field.path" :value="field.path">{{ field.label }}</option>
          </optgroup>
          <template v-else><option v-for="field in group.fields" :key="field.path" :value="field.path">{{ field.label }}</option></template>
        </template>
      </select>
    </label>
  </div>
</template>
<style scoped>
.field-picker { display: flex; flex-wrap: wrap; gap: .5rem; }
label { display: grid; gap: .25rem; }
</style>
