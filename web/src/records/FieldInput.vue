<script setup lang="ts">
import PersonIndicator from './PersonIndicator.vue';
import ErrorText from '../app/ErrorText.vue';
import PolyLookupInput from './PolyLookupInput.vue';
import { valueDirection } from './direction.ts';
import { computed, useId, watch, ref } from "vue";
import type { Field } from "../api";
import {
  bounds,
  formatValue,
  isNumeric,
  isRequired,
  validateDecimal,
  type ControlValue,
} from "./fields";
import { t } from "../i18n";

import { statusOptions } from './campaign-member.ts';
import LoadingSpinner from '../app/LoadingSpinner.vue';
import { errorCode } from './errors.ts';

const props = defineProps<{
  field: Field;
  initialTarget?: string;
  statusCampaign?: string;
  label: string;
  modelValue: ControlValue;
  disabled: boolean;
  readonly: boolean;
  display: unknown;
  locale: string;
  currency: string;
  lookupOptions: { id: string; name: string; person?: boolean }[];
  creating: boolean;
  error?: string;
}>();
const emit = defineEmits<{ "update:modelValue": [value: ControlValue] }>();

const text = computed({
  get: () => (typeof props.modelValue === "string" ? props.modelValue : ""),
  set: (v: string) => emit("update:modelValue", v),
});
const checked = computed({
  get: () => props.modelValue === true,
  set: (v: boolean) => emit("update:modelValue", v),
});
const selected = computed(() =>
  Array.isArray(props.modelValue) ? props.modelValue : [],
);
function toggle(value: string, on: boolean) {
  const next = selected.value.filter((v) => v !== value);
  if (on) next.push(value);
  emit("update:modelValue", next);
}
const statuses = ref<string[]>([]);
const statusError = ref('');
const statusLoading = ref(false);
watch(() => props.statusCampaign, async (campaign, _, onCleanup) => {
  let current = true;
  onCleanup(() => { current = false; });
  statuses.value = [];
  statusError.value = '';
  statusLoading.value = false;
  if (props.readonly || campaign === undefined) return;
  if (props.creating) text.value = '';
  if (!campaign) return;
  statusLoading.value = true;
  try {
    const result = await statusOptions(campaign);
    if (!current) return;
    statuses.value = result.labels;
    if (props.creating) text.value = result.selected;
  } catch (error) {
    if (current) statusError.value = errorCode(error);
  } finally { if (current) statusLoading.value = false; }
}, { immediate: true });
const options = computed(() => {
  const list = props.statusCampaign !== undefined
    ? statuses.value.map(value => ({ value, label: value }))
    : (props.field.picklistValues ?? []).filter((p) => p.active);
  const current = text.value;
  // An unrestricted picklist may hold a value that is not in its list.
  if (current && !list.some((p) => p.value === current))
    return [
      ...list,
      { value: current, label: current, active: true, defaultValue: false },
    ];
  return list;
});
const lookups = computed(() => {
  const current = text.value;
  if (current && !props.lookupOptions.some((o) => o.id === current))
    return [...props.lookupOptions, { id: current, name: current }];
  return props.lookupOptions;
});
// Stable element ids for the datalist and the described-by hint.
const uid = useId();
const listId = `lookup-${uid}`;
const hintId = `hint-${uid}`;
const errorId = `error-${uid}`;
const errorAttrs = computed(() => ({
  'data-field': props.field.name,
  'aria-invalid': props.error ? 'true' as const : undefined,
  'aria-describedby': props.error ? errorId : undefined,
}));
function described(hint: boolean) { return [props.error ? errorId : '', hint ? hintId : ''].filter(Boolean).join(' ') || undefined; }
const required = computed(() => isRequired(props.field, props.creating));
const textArea = computed(() => props.field.type === "textarea");
const inputType = computed(
  () =>
    (
      ({
        email: "email",
        phone: "tel",
        date: "date",
        datetime: "datetime-local",
      }) as Record<string, string>
    )[props.field.type] ?? "text",
);
// Formatted preview of a valid number in the UI locale and tenant currency.
const preview = computed(() => {
  if (!isNumeric(props.field) || text.value === "") return "";
  const [precision, scale] = bounds(props.field);
  if (validateDecimal(text.value, precision, scale) !== "ok") return "";
  return formatValue(
    props.field,
    text.value.trim(),
    props.locale,
    props.currency,
  );
});
function checkDecimal(event: Event) {
  const input = event.target as HTMLInputElement;
  const [precision, scale] = bounds(props.field);
  const result =
    input.value === "" ? "ok" : validateDecimal(input.value, precision, scale);
  input.setCustomValidity(
    result === "syntax"
      ? t("field.invalidNumber")
      : result === "range"
        ? t("field.numberRange")
        : "",
  );
}
</script>

<template>
  <label v-if="readonly" class="read-only"
    >{{ label
    }}<output :data-field="field.name"><bdi :dir="valueDirection(field)">{{
      formatValue(field, display, locale, currency)
    }}</bdi></output></label
  >
  <label v-else-if="field.type === 'boolean'" class="checkbox"
    ><input v-bind="errorAttrs" v-model="checked" type="checkbox" :disabled="disabled" />{{
      label
    }}</label
  >
  <fieldset v-bind="errorAttrs" tabindex="-1" v-else-if="field.type === 'multipicklist'" class="multi">
    <legend>{{ label }}</legend>
    <label
      v-for="option in (field.picklistValues ?? []).filter((p) => p.active)"
      :key="option.value"
      ><input v-bind="errorAttrs"
        type="checkbox"
        :checked="selected.includes(option.value)"
        :disabled="disabled"
        @change="
          toggle(option.value, ($event.target as HTMLInputElement).checked)
        "
      />{{ option.label }}</label
    >
  </fieldset>
  <template v-else-if="field.type === 'picklist'">
    <label :for="uid">{{ label }}</label>
    <select :id="uid" v-bind="errorAttrs"
      v-model="text"
      :required="required"
      :disabled="disabled || (statusCampaign !== undefined && !statuses.length)"
      :aria-busy="statusLoading || undefined"
    >
      <option v-if="field.nillable" value="">{{ t("field.none") }}</option>
      <option
        v-for="option in options"
        :key="option.value"
        :value="option.value"
      >
        {{ option.label }}
      </option>
    </select>
    <LoadingSpinner v-if="statusLoading" inline />
  </template>
  <PolyLookupInput v-else-if="field.type === 'reference' && field.referenceTo && field.referenceTo.length > 1"
    v-model="text" :targets="field.referenceTo" :initial-target="initialTarget" :label="label" :disabled="disabled"
    :required="required" :field-name="field.name" :error-id="error ? errorId : undefined" />
  <template v-else-if="field.type === 'reference'">
    <label :for="uid">{{ label }}</label>
    <input :id="uid" v-bind="errorAttrs"
      v-model="text"
      type="text"
      dir="ltr"
      autocomplete="off"
      :list="listId"
      :required="required"
      :placeholder="t('field.lookupManual')"
      :disabled="disabled" />
    <datalist :id="listId">
      <option v-for="option in lookups" :key="option.id" :value="option.id">
        {{ option.name }}<PersonIndicator v-if="option.person" text-only />
      </option>
    </datalist>
  </template>
  <template v-else-if="isNumeric(field)">
    <label :for="uid">{{ label }}</label>
    <input :id="uid" v-bind="errorAttrs"
      v-model="text"
      type="text"
      dir="ltr"
      inputmode="decimal"
      autocomplete="off"
      :aria-describedby="described(!!preview)"
      :required="required"
      :disabled="disabled"
      @input="checkDecimal" />
    <small
      v-if="preview"
      :id="hintId"
      class="hint field-hint"
      dir="ltr"
      data-testid="number-preview"
      >{{ preview }}</small
    >
  </template>
  <template v-else-if="textArea">
    <label :for="uid">{{ label }}</label>
    <textarea :id="uid" v-bind="errorAttrs"
      v-model="text"
      :required="required"
      :maxlength="field.length || undefined"
      :disabled="disabled"
    ></textarea>
  </template>
  <template v-else>
    <label :for="uid">{{ label }}</label>
    <input :id="uid" v-bind="errorAttrs"
      v-model="text"
      :type="inputType"
      :dir="valueDirection(field)"
      :inputmode="field.type === 'url' ? 'url' : undefined"
      :aria-describedby="described(field.type === 'datetime')"
      :required="required"
      :maxlength="field.length || undefined"
      :disabled="disabled" />
    <small
      v-if="field.type === 'datetime'"
      :id="hintId"
      class="hint field-hint"
      >{{ t("field.timeZone") }}</small
    >
  </template>
  <p v-if="statusError" role="alert" class="p-error"><ErrorText :code="statusError" /></p>
  <p v-if="error && !readonly" :id="errorId" class="p-error"><ErrorText :code="error" /></p>
</template>
