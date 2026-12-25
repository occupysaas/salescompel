<script setup lang="ts">
import { computed } from 'vue';
import { t } from '../i18n';
import { sessionDateFormat } from '../session.ts';
import HomePage from './HomePage.vue';
import HomeCard from './HomeCard.vue';
import HomeChart from './HomeChart.vue';
import HomeFigure from './HomeFigure.vue';
import HomeList from './HomeList.vue';
import SourceCard from './cards/SourceCard.vue';
import { marketingQueries, weekKey, weeks } from './home-queries.ts';
import { allOk, figure, lastWeeks, number, rowsOf } from './home-shape.ts';
import type { HomeState } from './home-state.ts';
import { emails } from './sources.ts';
import { useHome } from './use-home.ts';
const props = defineProps<{ state?: HomeState }>();
const home = useHome(marketingQueries, props.state, emails);
const { state, format, locale, today } = home;
const figures = [{ key: 'activeCampaigns', to: '/o/Campaign' }, { key: 'newLeads', to: '/o/Lead' }, { key: 'openLeads', to: '/o/Lead' }];
const weekKeys = Array.from({ length: weeks }, (_, ago) => weekKey(ago));
const weekResult = computed(() => allOk(state.cards[weekKeys[0]!], ...weekKeys.slice(1).map(key => state.cards[key])));
const weekPoints = computed(() => lastWeeks(weekKeys.map(key => figure(rowsOf(state.cards[key])).count), today.value));
const time = (value: string) => { const at = new Date(value); return Number.isNaN(at.getTime()) ? value : sessionDateFormat(locale.value, { dateStyle: 'medium', timeStyle: 'short' }).format(at); };
</script>
<template>
  <HomePage :title="t('nav.marketingHome')" :menu="t('preview.nav.marketing')" :home="home">
    <template #figures>
      <HomeFigure v-for="f in figures" :key="f.key" :title="t(`home.${f.key}`)" :to="f.to" :result="state.cards[f.key]" :value="format.count(figure(rowsOf(state.cards[f.key])).count)" @retry="state.retry(f.key)" />
    </template>
    <SourceCard :home="home" />
    <HomeCard :title="t('home.leadsByWeek')" to="/o/Lead" :result="weekResult" @retry="state.retry(...weekKeys)">
      <HomeChart kind="columns" :title="t('home.leadsByWeek')" :points="weekPoints" :axis="t('home.week')" :measure="t('preview.nav.leads')" :label="format.week" :format="format.count" />
    </HomeCard>
    <HomeCard :title="t('home.activeCampaigns')" to="/o/Campaign" :result="state.cards.campaigns" @retry="state.retry('campaigns')">
      <HomeList :rows="rowsOf(state.cards.campaigns)" :empty="t('home.noCampaigns')" more="/o/Campaign" v-slot="{ row }">
        <RouterLink :to="`/r/Campaign/${row.Id}`"><bdi>{{ row.Name }}</bdi></RouterLink>
        <div class="p-home-meta">{{ t('home.campaignCounts', { leads: format.count(number(row.NumberOfLeads)), responses: format.count(number(row.NumberOfResponses)) }) }}</div>
      </HomeList>
    </HomeCard>
    <HomeCard :title="t('listEmail.historyTitle')" to="/list-emails" :result="state.cards.emails" @retry="state.retry('emails')">
      <HomeList :rows="rowsOf(state.cards.emails)" :empty="t('listEmail.none')" more="/list-emails" v-slot="{ row }">
        <RouterLink :to="`/list-emails/${encodeURIComponent(row.id)}`"><bdi>{{ time(row.createdDate) }}</bdi></RouterLink>
        <div class="p-home-meta">{{ t('home.emailCounts', { total: format.count(row.total), sent: format.count(row.sent), failed: format.count(row.failed) }) }}</div>
      </HomeList>
    </HomeCard>
  </HomePage>
</template>
