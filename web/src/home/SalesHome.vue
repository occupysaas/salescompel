<script setup lang="ts">
import { computed } from 'vue';
import { t } from '../i18n';
import HomePage from './HomePage.vue';
import HomeCard from './HomeCard.vue';
import HomeChart from './HomeChart.vue';
import HomeFigure from './HomeFigure.vue';
import WonCard from './cards/WonCard.vue';
import ForecastCard from './cards/ForecastCard.vue';
import DealCard from './cards/DealCard.vue';
import TaskCard from './cards/TaskCard.vue';
import { salesQueries } from './home-queries.ts';
import { allOk, byStage, figure, rowsOf } from './home-shape.ts';
import type { HomeState } from './home-state.ts';
import { useHome } from './use-home.ts';
const props = defineProps<{ state?: HomeState }>();
const home = useHome(salesQueries, props.state);
const { state, format } = home;
const figures = computed(() => (['pipeline', 'closing', 'won'] as const).map(key => ({ key, ...figure(rowsOf(state.cards[key])) })));
const stages = computed(() => byStage(rowsOf(state.cards.byStage), rowsOf(state.cards.stages).map(r => String(r.MasterLabel))));
</script>
<template>
  <HomePage :title="t('nav.salesHome')" :menu="t('preview.nav.sales')" :home="home" scoped>
    <template #figures>
      <HomeFigure v-for="f in figures" :key="f.key" :title="t(`home.${f.key}`)" to="/o/Opportunity" :result="state.cards[f.key]" :value="format.money(f.value)" :note="format.deals(f.count)" @retry="state.retry(f.key)" />
    </template>
    <HomeCard :title="t('home.byStage')" to="/o/Opportunity" :result="allOk(state.cards.byStage, state.cards.stages)" @retry="state.retry('byStage', 'stages')">
      <HomeChart kind="bars" :title="t('home.byStage')" :points="stages" :axis="t('home.stage')" :measure="t('home.amount')" :label="format.name" :format="v => format.money(v)" :note="p => format.deals(p.count ?? 0)" />
    </HomeCard>
    <WonCard :home="home" />
    <ForecastCard :home="home" />
    <DealCard :home="home" />
    <TaskCard :home="home" />
  </HomePage>
</template>
