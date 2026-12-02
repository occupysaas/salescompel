<script setup lang="ts">
import { t } from '../i18n';
import { objects } from './catalog';
</script>
<template>
  <section class="p-panel">
    <h1 tabindex="-1">{{ t('app.home') }}</h1>
    <p>{{ t('app.homeHint') }}</p>
    <ul><li v-for="object in objects" :key="object.name"><RouterLink :to="`/o/${encodeURIComponent(object.name)}`">{{ object.labelPlural }}</RouterLink></li></ul>
  </section>
</template>
