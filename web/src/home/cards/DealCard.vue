<script setup lang="ts">
import { computed } from 'vue';
import { t } from '../../i18n';
import HomeCard from '../HomeCard.vue';
import HomeList from '../HomeList.vue';
import type { Home } from '../use-home.ts';
import { unlessHidden, number, rowsOf } from '../home-shape.ts';
const props = defineProps<{ home: Home }>();
// Without several currencies the first query names a field that doesn't exist. Any other failure is the card's error:
// the deals would show the main currency in place of their own.
const result = computed(() => unlessHidden(props.home.state.cards.dealsWithCurrency, props.home.state.cards.deals));
</script>
<template>
  <HomeCard :title="t('home.closingDeals')" to="/o/Opportunity" :result="result" @retry="home.state.retry('dealsWithCurrency', 'deals')">
    <HomeList :rows="rowsOf(result)" :empty="t('home.noClosingDeals')" more="/o/Opportunity" v-slot="{ row }">
      <RouterLink :to="`/r/Opportunity/${row.Id}`"><bdi>{{ row.Name }}</bdi></RouterLink>
      <div class="p-home-meta">
        <bdi v-if="row.Account?.Name">{{ row.Account.Name }}</bdi><bdi>{{ row.StageName }}</bdi>
        <bdi v-if="row.Amount != null">{{ home.format.money(number(row.Amount), row.CurrencyIsoCode ?? undefined) }}</bdi>
        <bdi>{{ home.format.date(row.CloseDate) }}</bdi><strong v-if="row.CloseDate < home.today.value">{{ t('home.overdue') }}</strong>
      </div>
    </HomeList>
  </HomeCard>
</template>
