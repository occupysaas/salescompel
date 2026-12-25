<script setup lang="ts">
import { computed } from 'vue';
import { t } from '../i18n';
import type { Row } from './home-api.ts';
import { listLimit } from './home-queries.ts';
const props = defineProps<{ rows: Row[]; empty: string; /** Where the rest of the records are. */ more?: string }>();
const shown = computed(() => props.rows.slice(0, listLimit));
</script>
<template>
  <p v-if="!rows.length" role="status">{{ empty }}</p>
  <template v-else>
    <ul><li v-for="(row, i) in shown" :key="row.Id ?? row.id ?? i"><slot :row="row" /></li></ul>
    <p v-if="more && rows.length > shown.length" class="more"><RouterLink :to="more">{{ t('home.showAll') }}</RouterLink></p>
  </template>
</template>
<style scoped>
ul { list-style: none; margin: 0; padding: 0; }
li { padding-block: .6rem; border-block-end: 1px solid var(--p-hair); overflow-wrap: anywhere; }
li:last-child { border: 0; }
.more { margin: .75rem 0 0; }
</style>
