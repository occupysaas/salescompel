<script setup lang="ts">
import { computed } from 'vue';
import { t } from '../../i18n';
import HomeCard from '../HomeCard.vue';
import HomeChart from '../HomeChart.vue';
import type { Home } from '../use-home.ts';
import { rowsOf, topSources } from '../home-shape.ts';
const props = defineProps<{ home: Home }>();
const points = computed(() => topSources(rowsOf(props.home.state.cards.leadSources), 7));
</script>
<template>
  <HomeCard :title="t('home.leadsBySource')" to="/o/Lead" :result="home.state.cards.leadSources" @retry="home.state.retry('leadSources')">
    <HomeChart kind="bars" :title="t('home.leadsBySource')" :points="points" :axis="t('home.source')" :measure="t('preview.nav.leads')" :label="home.format.name" :format="home.format.count" />
  </HomeCard>
</template>
