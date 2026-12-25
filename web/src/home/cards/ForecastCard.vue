<script setup lang="ts">
// The person's own forecast. A quota that fails to load is the card's error, so it never looks like having none.
import { computed } from 'vue';
import { t } from '../../i18n';
import HomeCard from '../HomeCard.vue';
import type { Home } from '../use-home.ts';
import { allOk, number, rowsOf } from '../home-shape.ts';
const props = defineProps<{ home: Home }>();
const categories = ['ClosedOnly', 'CommitOnly', 'BestCaseOnly', 'PipelineOnly'];
const result = computed(() => allOk(props.home.state.cards.forecast, props.home.state.cards.quota));
const amounts = computed(() => rowsOf(props.home.state.cards.forecast));
const quota = computed(() => rowsOf(props.home.state.cards.quota)[0]?.total ?? null);
const amount = (category: string) => number(amounts.value.find(r => r.ForecastingItemCategory === category)?.total);
</script>
<template>
  <HomeCard :title="t('home.forecast')" to="/forecasts" :result="result" @retry="home.state.retry('forecast', 'quota')">
    <p v-if="!amounts.length && quota === null" role="status">{{ t('forecasts.empty') }}</p>
    <dl v-else>
      <div v-for="category in categories" :key="category"><dt>{{ t(`forecasts.category.${category}`) }}</dt><dd><bdi>{{ home.format.money(amount(category)) }}</bdi></dd></div>
      <div v-if="quota !== null" class="quota"><dt>{{ t('forecasts.quota') }}</dt><dd><bdi>{{ home.format.money(number(quota)) }}</bdi></dd></div>
    </dl>
  </HomeCard>
</template>
<style scoped>
dl { margin: 0; }
dl dt { margin: 0; font-size: inherit; color: inherit; }
dl div { display: flex; justify-content: space-between; gap: 1rem; padding-block: .5rem; border-block-end: 1px solid var(--p-hair); }
dl div:last-child { border: 0; }
dd { margin: 0; }
.quota { font-weight: 700; }
</style>
