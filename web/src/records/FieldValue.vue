<script setup lang="ts">
import { valueDirection } from './direction.ts';
import { computed } from 'vue';
import type { Field, RecordData } from '../api.ts';
import { formatValue } from './fields.ts';
import { language, languages } from '../i18n';
import { cell } from './list-state.ts';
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
const text = computed(() => {
  const raw = props.field.name.split('.').reduce<unknown>((row, name) =>
    row && typeof row === 'object' ? (row as RecordData)[name] : undefined, props.record);
  if (props.field.type === 'reference') return link.value.text;
  if (props.field.nameField && raw && typeof raw === 'object') {
    const name = raw as Record<string, unknown>;
    return ['salutation', 'firstName', 'middleName', 'lastName', 'suffix'].map(k => name[k]).filter(Boolean).join(' ');
  }
  const locale = languages.find(l => l.code === language.value)?.bcp47 ?? 'en-US';
  // Multi-currency orgs: an amount is in its own record's currency (Plan 54).
  const own = props.record.CurrencyIsoCode;
  return formatValue(props.field, raw, locale, typeof own === 'string' && own ? own : props.currency);
});
</script>
<template>
  <RouterLink v-if="field.type === 'reference' && link.to" :to="link.to"><bdi>{{ text }}</bdi></RouterLink>
  <bdi v-else :dir="valueDirection(field)">{{ text }}</bdi>
</template>
