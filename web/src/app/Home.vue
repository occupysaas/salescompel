<script setup lang="ts">
import { t } from '../i18n';
import { objects, catalogLoading } from './catalog';
import LoadingSpinner from './LoadingSpinner.vue';
import ItemsToApprove from './ItemsToApprove.vue';
</script>
<template>
  <section class="p-panel">
    <h1 tabindex="-1">{{ t('app.home') }}</h1>
    <p>{{ t('app.homeHint') }}</p>
    <div :aria-busy="catalogLoading">
      <LoadingSpinner v-if="catalogLoading" />
      <ul v-else><li v-for="object in objects" :key="object.name"><RouterLink :to="`/o/${encodeURIComponent(object.name)}`">{{ object.labelPlural }}</RouterLink></li></ul>
    </div>
  </section>
  <ItemsToApprove />
</template>
