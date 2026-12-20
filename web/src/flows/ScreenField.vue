<script setup lang="ts">
import { computed, ref, useId } from 'vue';
import { t } from '../i18n';
import { RawNumber } from '../records/fields.ts';
import type { Answer, FieldView, FieldError } from './screen-flows-api.ts';
import RichText from './RichText.vue';
import ScreenLookup from './ScreenLookup.vue';
const props = defineProps<{ field: FieldView; runId: string; modelValue: Answer; disabled: boolean; error?: FieldError }>();
const emit = defineEmits<{ 'update:modelValue': [value: Answer]; blur: [] }>();
const id = useId(), root = ref<HTMLElement>();
defineExpose({ focus() {
  const input = root.value?.querySelector<HTMLElement>('input, select, textarea');
  (input ?? root.value?.querySelector('fieldset'))?.focus();
} });
const attrs = computed(() => ({
  'aria-invalid': props.error ? true : undefined,
  'aria-describedby': [props.error && (id + '-error'), props.field.help && (id + '-help')].filter(Boolean).join(' ') || undefined,
}));
const group = computed(() => ['checkboxGroup', 'radio'].includes(props.field.type));
const numeric = computed(() => props.field.type === 'currency' || props.field.type === 'number');
const check = computed(() => props.field.type === 'checkbox' || props.field.type === 'toggle');
const selected = computed(() => Array.isArray(props.modelValue) ? props.modelValue : []);
const inputType = computed(() => ({ date: 'date', datetime: 'datetime-local', email: 'email', phone: 'tel', url: 'url' } as Record<string, string>)[props.field.type] ?? 'text');
const numberDraft = ref<string>();
const text = computed(() => {
  if (numeric.value && numberDraft.value !== undefined) return numberDraft.value;
  const value = String(props.modelValue ?? '');
  if (props.field.type !== 'datetime' || !value) return value;
  const date = new Date(value);
  if (!Number.isFinite(+date)) return value;
  return new Date(+date - date.getTimezoneOffset() * 60000).toISOString().slice(0, 19);
});
function input(e: Event) {
  let value = (e.target as HTMLInputElement).value;
  if (numeric.value) {
    numberDraft.value = value;
    // Normalize ordinary editor spellings (.5, 001, 1.) to valid JSON
    // literals. Invalid unfinished text stays editable; the server rejects it.
    const m = /^([+-]?)(\d*)(?:\.(\d*))?([eE][+-]?\d+)?$/.exec(value);
    if (m && (m[2] || m[3])) {
      const literal = (m[1] === '-' ? '-' : '') + (m[2].replace(/^0+/, '') || '0') +
        (m[3] ? '.' + m[3] : '') + (m[4] ?? '');
      emit('update:modelValue', new RawNumber(literal));
      return;
    }
  }
  if (props.field.type === 'datetime' && value) value = new Date(value).toISOString();
  emit('update:modelValue', value);
}
function pick(e: Event) {
  const el = e.target as HTMLSelectElement;
  if (!el.multiple) { emit('update:modelValue', el.value || null); return; }
  const ids = Array.from(el.selectedOptions, option => option.value);
  emit('update:modelValue', [...selected.value.filter(id => ids.includes(id)), ...ids.filter(id => !selected.value.includes(id))]);
}
function choose(id: string, checked: boolean) {
  emit('update:modelValue', props.field.type === 'radio' ? id :
    checked ? [...selected.value, id] : selected.value.filter(v => v !== id));
}
function leave(e: FocusEvent) {
  numberDraft.value = undefined;
  if (!(e.currentTarget as HTMLElement).contains(e.relatedTarget as Node | null)) emit('blur');
}
</script>
<template>
  <div ref="root" class="screen-field" @focusout="leave">
    <RichText v-if="field.type === 'displayText'" :nodes="field.content" />
    <fieldset v-else-if="group" tabindex="-1" :disabled="disabled" :aria-describedby="attrs['aria-describedby']">
      <legend><span v-if="field.required" aria-hidden="true">* </span><bdi>{{ field.label }}</bdi></legend>
      <div v-for="(choice, index) in field.choices" :key="choice.id">
        <input :id="id + '-' + index" v-bind="attrs" :type="field.type === 'radio' ? 'radio' : 'checkbox'" :name="id"
          :required="field.required && field.type === 'radio'" :value="choice.id" :checked="field.type === 'radio' ? modelValue === choice.id : selected.includes(choice.id)"
          @change="choose(choice.id, ($event.target as HTMLInputElement).checked)" />
        <label :for="id + '-' + index"><bdi>{{ choice.label }}</bdi></label>
      </div>
    </fieldset>
    <template v-else>
      <label :for="id"><span v-if="field.required" aria-hidden="true">* </span><bdi>{{ field.label }}</bdi></label>
      <ScreenLookup v-if="field.type === 'lookup'" :id="id" v-bind="attrs" :run-id="runId" :field="field.name" :initial-label="field.valueLabel"
        :model-value="text" :required="field.required" :disabled="disabled" @update:model-value="emit('update:modelValue', $event)" />
      <bdi v-else-if="field.type === 'dropdown' || field.type === 'multiselect'">
        <select :id="id" v-bind="attrs" :required="field.required"
          :disabled="disabled" :multiple="field.type === 'multiselect'" @change="pick">
          <option v-if="field.type === 'dropdown'" value="" :selected="!modelValue">{{ t('field.none') }}</option>
          <option v-for="c in field.choices" :key="c.id" :value="c.id" dir="auto" :selected="modelValue === c.id || selected.includes(c.id)">{{ c.label }}</option>
        </select>
      </bdi>
      <textarea v-else-if="field.type === 'longText'" :id="id" v-bind="attrs" :required="field.required" :disabled="disabled" :maxlength="field.maxLength || 131072" :value="text" @input="input" />
      <input v-else-if="check" :id="id" v-bind="attrs" type="checkbox" :role="field.type === 'toggle' ? 'switch' : undefined" :disabled="disabled" :checked="modelValue === true"
        @change="emit('update:modelValue', ($event.target as HTMLInputElement).checked)" />
      <input v-else :id="id" v-bind="attrs" :type="inputType" :step="field.type === 'datetime' ? 1 : undefined" :inputmode="numeric ? 'decimal' : undefined"
        :required="field.required" :disabled="disabled" :maxlength="field.maxLength || undefined" :value="text" @input="input" />
    </template>
    <p v-if="field.help" :id="id + '-help'"><bdi>{{ field.help }}</bdi></p>
    <p v-if="error" :id="id + '-error'" class="p-error" role="alert"><bdi>{{ error.message || t('screenFlow.' + error.code) }}</bdi></p>
  </div>
</template>
<style scoped>
.screen-field { margin-block: .75rem; }
.screen-field > label { display: block; }
.screen-field :is(input, textarea, select) { max-inline-size: 100%; }
</style>
