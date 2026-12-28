<script setup lang="ts">
// A list of conversion errors, warnings or notes of an External Service: each with its JSON pointer (where in the
// document), the server's text and its code. The server's texts name places and codes only, never a value.
import { t } from '../i18n';
import type { IssueRow } from './external-services-api.ts';
defineProps<{ title: string; items: IssueRow[]; kind: string; alert?: boolean }>();
</script>
<template>
  <section v-if="items.length" :data-issues="kind" :role="alert ? 'alert' : undefined">
    <h3>{{ title }}</h3>
    <ul>
      <li v-for="(item, i) in items" :key="i" data-issue>
        <template v-if="item.pointer"><span class="at">{{ t('setup.externalServices.at') }}</span>{{ ' ' }}<bdi dir="ltr" data-pointer>{{ item.pointer }}</bdi>{{ ': ' }}</template>
        <bdi>{{ item.text }}</bdi>{{ ' ' }}<bdi dir="ltr" class="code">{{ item.code }}</bdi>
      </li>
    </ul>
  </section>
</template>
<style scoped>
.at { font-weight: 600; }
.code { color: var(--p-muted); font-size: .875rem; }
ul { margin-block: .25rem .75rem; padding-inline-start: 1.25rem; }
</style>
