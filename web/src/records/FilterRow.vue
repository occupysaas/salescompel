<script setup lang="ts">
import { computed } from 'vue';
import { language, t } from '../i18n';
import type { Field } from '../api.ts';
import FieldInput from './FieldInput.vue';
import { controlValue, filterValue, operators } from './list-view-state.ts';
import type { ListFilter } from './list-views.ts';
const props = defineProps<{
  modelValue: ListFilter;
  fields: Field[];
  index: number;
  disabled: boolean;
  error?: string;
  selectedField?: Field;
}>();
const emit = defineEmits<{
  'update:modelValue': [filter: ListFilter];
  remove: [];
}>();
const field = computed(() =>
  props.selectedField ?? props.fields.find((f) => f.name === props.modelValue.field),
);
// Filter values are optional strings, independent of record create requirements.
// Picklists accept several values. Dates accept ISO text and SOQL date literals.
const inputField = computed(() =>
  field.value
    ? {
        ...field.value,
        nillable: true,
        defaultedOnCreate: true,
        type:
          props.selectedField && ['picklist', 'multipicklist', 'reference'].includes(field.value.type)
            ? 'string'
            : field.value.type === 'picklist'
            ? 'multipicklist'
            : ['date', 'datetime'].includes(field.value.type)
              ? 'string'
              : field.value.type,
      }
    : null,
);
function selectField(name: string) {
  const f = props.fields.find((f) => f.name === name);
  if (f)
    emit('update:modelValue', {
      field: name,
      operation: operators(f)[0] ?? 'equals',
      value: f.type === 'boolean' ? 'false' : '',
    });
}
</script>
<template>
  <fieldset class="list-filter" :disabled="disabled">
    <legend>{{ t('listView.filterNumber', { count: index + 1 }) }}</legend>
    <span v-if="selectedField"><bdi>{{ selectedField.label ?? selectedField.name }}</bdi></span>
    <label v-else
      >{{ t('listView.field') }}
      <select
        :aria-label="t('listView.field')"
        :value="modelValue.field"
        @change="selectField(($event.target as HTMLSelectElement).value)"
      >
        <option v-if="!field" :value="modelValue.field">
          {{ modelValue.field }}
        </option>
        <option v-for="f in fields" :key="f.name" :value="f.name">
          {{ f.label ?? f.name }}
        </option>
      </select>
    </label>
    <label
      >{{ t('listView.operation') }}
      <select
        :aria-label="t('listView.operation')"
        :value="modelValue.operation"
        @change="
          emit('update:modelValue', {
            ...modelValue,
            operation: ($event.target as HTMLSelectElement).value,
          })
        "
      >
        <option
          v-for="op in field ? operators(field) : []"
          :key="op"
          :value="op"
        >
          {{ t(`listView.op.${op}`) }}
        </option>
      </select>
    </label>
    <FieldInput
      v-if="field && inputField"
      :field="inputField"
      :label="t('listView.value')"
      :model-value="controlValue(field, modelValue.value)"
      :disabled="disabled"
      :readonly="false"
      :display="modelValue.value"
      :locale="language"
      currency="USD"
      :lookup-options="[]"
      :creating="false"
      :error="error"
      @update:model-value="
        emit('update:modelValue', { ...modelValue, value: filterValue($event) })
      "
    />
    <p v-if="field && ['date', 'datetime'].includes(field.type)" class="hint">
      {{ t('listView.dateHint') }}
    </p>
    <p v-if="error && !field" class="p-error" role="alert">{{ error }}</p>
    <button type="button" @click="emit('remove')">
      {{ t('listView.removeFilter') }}
    </button>
  </fieldset>
</template>
<style scoped>
.list-filter {
  display: flex;
  flex-wrap: wrap;
  align-items: end;
  gap: 1rem;
  margin-block: 1rem;
  border: 1px solid var(--p-hair);
}
.list-filter label {
  display: grid;
  gap: 0.3rem;
}
</style>
