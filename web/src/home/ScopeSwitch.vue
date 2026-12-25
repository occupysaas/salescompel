<script setup lang="ts">
// Whether Home and Sales home cover the person's own deals and leads, or all that they may see.
import { t } from '../i18n';
import { usePreferencesStore } from '../stores/preferences.ts';
const preferences = usePreferencesStore();
</script>
<template>
  <div role="group" class="scope" :aria-label="t('home.scope')">
    <button v-for="scope in (['mine', 'all'] as const)" :key="scope" type="button" :aria-pressed="preferences.homeScope === scope" @click="preferences.setHomeScope(scope)">{{ t(`home.${scope}`) }}</button>
  </div>
</template>
<style scoped>
.scope { display: flex; }
.scope button + button { border-inline-start: 0; }
.scope [aria-pressed="true"] { background: var(--p-selected); color: var(--p-selected-text); font-weight: 700; box-shadow: inset 0 -3px var(--p-selected-rule); }
</style>
