<script setup lang="ts">
import { valueDirection } from './direction.ts';
import { computed } from 'vue';
import type { Field, RecordData } from '../api.ts';
import { formatValue } from './fields.ts';
import { language, languages } from '../i18n';
import { cell } from './list-state.ts';
import FormulaMarkup from './FormulaMarkup.vue';
import { markupFormula } from './formula-markup.ts';
const props = defineProps<{ object: string; record: RecordData; field: Field; currency: string }>();
const link = computed(() => {
  if (['Task', 'Event'].includes(props.object) && ['WhoId', 'WhatId'].includes(props.field.name)) {
    const related = props.record[props.field.relationshipName ?? ''] as RecordData | null;
    const id = props.record[props.field.name];
    return { text: String(related?.Name || id || '—'), to: related?.Type && id
      ? `/r/${encodeURIComponent(String(related.Type))}/${encodeURIComponent(String(id))}` : undefined };
  }
  const result = cell(props.object, props.record, props.field);
  const id = props.record[props.field.name];
  // A link always has accessible text: without a related name it shows the id.
  const named = (text: string) => text && text !== '—' ? text : String(id || text || '—');
  if (props.field.type === 'reference' && !result.to && id && props.field.referenceTo?.length === 1) {
    return { text: named(result.text), to: `/r/${encodeURIComponent(props.field.referenceTo[0])}/${encodeURIComponent(String(id))}` };
  }
  return result.to ? { ...result, text: named(result.text) } : result;
});
const raw = computed(() => props.field.name.split('.').reduce<unknown>((row, name) =>
  row && typeof row === 'object' ? (row as RecordData)[name] : undefined, props.record));
// A Text formula's value may be a HYPERLINK or IMAGE result (Plan 64), but only when the formula's
// top-level call is one: a formula that passes a user's text through stays text. A name field is
// never one: a related list wraps it in its own link.
const formula = computed(() => props.field.calculatedFormula);
const markup = computed(() => props.field.calculated && markupFormula(formula.value) && !props.field.nameField && props.field.type === 'string' && typeof raw.value === 'string' ? raw.value : null);
const text = computed(() => {
  const value = raw.value;
  if (props.field.type === 'reference') return link.value.text;
  if (props.field.nameField && value && typeof value === 'object') {
    const name = value as Record<string, unknown>;
    return ['salutation', 'firstName', 'middleName', 'lastName', 'suffix'].map(k => name[k]).filter(Boolean).join(' ');
  }
  const locale = languages.find(l => l.code === language.value)?.bcp47 ?? 'en-US';
  // Multi-currency orgs: an amount is in its own record's currency (Plan 54).
  const own = props.record.CurrencyIsoCode;
  return formatValue(props.field, value, locale, typeof own === 'string' && own ? own : props.currency);
});
</script>
<template>
  <RouterLink v-if="field.type === 'reference' && link.to" :to="link.to"><bdi>{{ text }}</bdi></RouterLink>
  <FormulaMarkup v-else-if="markup !== null" :value="markup" :dir="valueDirection(field)" />
  <bdi v-else :dir="valueDirection(field)">{{ text }}</bdi>
</template>
