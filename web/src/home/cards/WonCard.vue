<script setup lang="ts">
import { computed } from 'vue';
import { t } from '../../i18n';
import HomeCard from '../HomeCard.vue';
import HomeChart from '../HomeChart.vue';
import type { Home } from '../use-home.ts';
import { months } from '../home-queries.ts';
import { lastMonths, rowsOf } from '../home-shape.ts';
const props = defineProps<{ home: Home }>();
const points = computed(() => lastMonths(rowsOf(props.home.state.cards.wonByMonth), props.home.today.value, months));
</script>
<template>
  <HomeCard :title="t('home.wonByMonth')" to="/o/Opportunity" :result="home.state.cards.wonByMonth" @retry="home.state.retry('wonByMonth')">
    <HomeChart kind="columns" :title="t('home.wonByMonth')" :points="points" :axis="t('forecasts.month')" :measure="t('home.amount')" :label="home.format.month" :format="v => home.format.money(v)" :short="home.format.shortMoney" />
  </HomeCard>
</template>
