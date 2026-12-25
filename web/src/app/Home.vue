<script setup lang="ts">
// What needs attention today in Sales, Marketing and Service.
import { computed } from 'vue';
import { t } from '../i18n';
import ItemsToApprove from './ItemsToApprove.vue';
import HomePage from '../home/HomePage.vue';
import HomeFigure from '../home/HomeFigure.vue';
import WonCard from '../home/cards/WonCard.vue';
import SourceCard from '../home/cards/SourceCard.vue';
import TaskCard from '../home/cards/TaskCard.vue';
import RecentCard from '../home/cards/RecentCard.vue';
import { homeQueries } from '../home/home-queries.ts';
import { figure, rowsOf } from '../home/home-shape.ts';
import type { HomeState } from '../home/home-state.ts';
import { recent } from '../home/sources.ts';
import { useHome } from '../home/use-home.ts';
const props = defineProps<{ state?: HomeState }>();
const home = useHome(homeQueries, props.state, recent);
const { state, format } = home;
const deals = computed(() => (['pipeline', 'closing'] as const).map(key => ({ key, ...figure(rowsOf(state.cards[key])) })));
</script>
<template>
  <HomePage :title="t('app.home')" :home="home" scoped>
    <template #figures>
      <HomeFigure v-for="f in deals" :key="f.key" :title="t(`home.${f.key}`)" to="/o/Opportunity" :result="state.cards[f.key]" :value="format.money(f.value)" :note="format.deals(f.count)" @retry="state.retry(f.key)" />
      <HomeFigure :title="t('home.newLeads')" to="/o/Lead" :result="state.cards.newLeads" :value="format.count(figure(rowsOf(state.cards.newLeads)).count)" @retry="state.retry('newLeads')" />
    </template>
    <WonCard :home="home" />
    <SourceCard :home="home" />
    <TaskCard :home="home" />
    <ItemsToApprove :reloads="home.reloads.value" />
    <RecentCard :home="home" />
  </HomePage>
</template>
