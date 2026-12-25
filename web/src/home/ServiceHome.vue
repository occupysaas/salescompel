<script setup lang="ts">
// Until Cases exist (roadmap item 14), Service offers the people it is for.
import { computed } from 'vue';
import { t } from '../i18n';
import { objects } from '../app/catalog.ts';
import HomePage from './HomePage.vue';
import RecentCard from './cards/RecentCard.vue';
import TaskCard from './cards/TaskCard.vue';
import { serviceQueries } from './home-queries.ts';
import type { HomeState } from './home-state.ts';
import { recent } from './sources.ts';
import { useHome } from './use-home.ts';
const props = defineProps<{ state?: HomeState }>();
const home = useHome(serviceQueries, props.state, recent);
const creatable = computed(() => ['Contact', 'Account'].filter(name => objects.value.some(o => o.name === name && o.createable)));
</script>
<template>
  <HomePage :title="t('nav.serviceHome')" :menu="t('nav.service')" :home="home">
    <template #actions><RouterLink v-for="name in creatable" :key="name" class="p-primary" :to="`/o/${name}/new`">{{ t(`home.new${name}`) }}</RouterLink></template>
    <RecentCard :home="home" />
    <TaskCard :home="home" />
  </HomePage>
</template>
