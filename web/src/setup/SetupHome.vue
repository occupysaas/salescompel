<script setup lang="ts">
// Setup's start page: pick an object to manage its validation rules or its formula fields.
import { t } from '../i18n';
import { objects, catalogLoading } from '../app/catalog';
import LoadingSpinner from '../app/LoadingSpinner.vue';
</script>
<template>
  <section class="p-panel">
    <h1 tabindex="-1">{{ t('setup.title') }}</h1>
    <p>{{ t('setup.chooseObject') }}</p>
    <div :aria-busy="catalogLoading">
      <LoadingSpinner v-if="catalogLoading" />
      <ul v-else>
        <li v-for="object in objects" :key="object.name">
          <bdi>{{ object.label }}</bdi>:
          <RouterLink :to="`/setup/objects/${encodeURIComponent(object.name)}/validation-rules`" :aria-label="`${object.label}: ${t('setup.rulesTitle')}`">{{ t('setup.rulesTitle') }}</RouterLink>,
          <RouterLink :to="`/setup/objects/${encodeURIComponent(object.name)}/formula-fields`" :aria-label="`${object.label}: ${t('setup.fieldsTitle')}`">{{ t('setup.fieldsTitle') }}</RouterLink>
        </li>
      </ul>
    </div>
  </section>
</template>
