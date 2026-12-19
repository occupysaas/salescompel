<script setup lang="ts">
// Forecasts (Plan 81): one month or quarter of forecast numbers for the signed-in user and everyone in a role below,
// by forecast category, against quota. A number opens the opportunities behind it in a modal (docs/ui-ux.md), where
// a manager also adjusts the Commit and Best Case forecasts of the people below.
import { computed, onBeforeUnmount, reactive, ref, useId } from 'vue';
import { t, language, languages } from '../i18n';
import { bootstrap } from '../session.ts';
import { corporateCurrency } from '../records/record-data.ts';
import AppModal from '../app/AppModal.vue';
import LoadingSpinner from '../app/LoadingSpinner.vue';
import RequestError from '../app/RequestError.vue';
import { forecastCategories, opportunityLimit, type ForecastCategory } from './forecast-api.ts';
import { ForecastState, periodMonths, type ForecastRow } from './forecast-state.ts';
const props = defineProps<{ state?: ForecastState }>();
const state = reactive(props.state ?? new ForecastState(t, bootstrap, corporateCurrency)) as ForecastState;
if (!props.state) void state.load();
onBeforeUnmount(() => state.cancel());
const id = useId();
const locale = computed(() => languages.find(l => l.code === language.value)?.bcp47 ?? 'en-US');
const money = (value: number | null, currency = '') => value === null ? '—' : new Intl.NumberFormat(locale.value, { style: 'currency', currency: currency || state.currency, maximumFractionDigits: 0 }).format(value);
const percent = (value: number | null) => value === null ? '—' : new Intl.NumberFormat(locale.value, { style: 'percent', maximumFractionDigits: 0 }).format(value);
const day = (value: string) => {
  const date = new Date(`${value}T00:00:00Z`);
  return Number.isNaN(date.getTime()) ? value : new Intl.DateTimeFormat(locale.value, { dateStyle: 'medium', timeZone: 'UTC' }).format(date);
};
const periodLabel = computed(() => {
  const p = state.period;
  if (p.kind === 'Quarter') return t('forecasts.quarter', { number: p.number, year: p.year });
  return new Intl.DateTimeFormat(locale.value, { month: 'long', year: 'numeric', timeZone: 'UTC' }).format(new Date(Date.UTC(p.year, periodMonths(p)[0]! - 1, 1)));
});
const category = (c: ForecastCategory) => t(`forecasts.category.${c}`);
const modal = ref<InstanceType<typeof AppModal>>();
function open(row: ForecastRow, c: ForecastCategory) { void state.open(row, c); modal.value?.open(); }
function closeDetail() { confirm.value?.close(); modal.value?.close(); state.close(); }
async function save() { if (await state.saveAdjustment()) closeDetail(); }
// Removing an adjustment changes the forecasts above: it asks first, in its own modal.
const confirm = ref<InstanceType<typeof AppModal>>();
function askRemove() { state.actionError = ''; confirm.value?.open(); }
async function remove() { if (await state.removeAdjustment()) closeDetail(); }
const otherCurrency = computed(() => !!state.detail?.opportunities.some(o => o.currency && o.currency !== state.currency));
const detailTitle = computed(() => state.detail ? t('forecasts.detailTitle', { category: category(state.detail.category), name: state.detail.row.user.name, period: periodLabel.value }) : '');
</script>
<template>
  <section :aria-busy="state.loading">
    <h1 tabindex="-1">{{ t('forecasts.title') }}</h1>
    <p>{{ t('forecasts.hint') }}</p>
    <div class="controls">
      <div role="group" :aria-label="t('forecasts.periodKind')">
        <button type="button" :aria-pressed="state.period.kind === 'Month'" :disabled="state.loading" @click="state.setKind('Month')">{{ t('forecasts.month') }}</button>
        <button type="button" :aria-pressed="state.period.kind === 'Quarter'" :disabled="state.loading" @click="state.setKind('Quarter')">{{ t('forecasts.quarterKind') }}</button>
      </div>
      <div role="group" :aria-label="t('forecasts.period')">
        <button type="button" :disabled="state.loading" @click="state.step(-1)">{{ t('forecasts.previous') }}</button>
        <strong aria-live="polite"><bdi>{{ periodLabel }}</bdi></strong>
        <button type="button" :disabled="state.loading" @click="state.step(1)">{{ t('forecasts.next') }}</button>
      </div>
    </div>
    <p v-if="state.error" class="p-error" role="alert"><RequestError :code="state.error" bare />
      <button type="button" @click="state.load()">{{ t('app.retry') }}</button>
    </p>
    <LoadingSpinner v-if="state.loading && !state.rows.length" />
    <div v-else-if="state.rows.length" class="p-table-wrap">
      <table>
        <caption>{{ t('forecasts.caption', { period: periodLabel }) }}</caption>
        <thead><tr>
          <th scope="col">{{ t('forecasts.person') }}</th><th scope="col" class="num">{{ t('forecasts.quota') }}</th>
          <th v-for="c in forecastCategories" :key="c" scope="col" class="num">{{ category(c) }}</th>
          <th scope="col" class="num">{{ t('forecasts.attainment') }}</th>
        </tr></thead>
        <tbody><tr v-for="row in state.rows" :key="row.user.id" :data-user="row.user.id">
          <th scope="row" :style="{ paddingInlineStart: `${row.depth * 1.5 + .5}rem` }">
            <span v-if="row.depth" class="p-sr-only">{{ t('forecasts.depth', { depth: row.depth }) }} </span><bdi>{{ row.user.name }}</bdi>
            <span v-if="!row.depth"> {{ t('forecasts.you') }}</span>
          </th>
          <td class="num">{{ money(row.quota) }}</td>
          <td v-for="c in forecastCategories" :key="c" class="num">
            <button type="button" class="amount" :aria-label="t('forecasts.openNumber', { category: category(c), name: row.user.name, amount: money(row.amounts[c]) })" @click="open(row, c)">{{ money(row.amounts[c]) }}<span
              v-if="row.adjusted[c]" aria-hidden="true">*</span></button>
            <span v-if="row.adjusted[c]" class="p-sr-only">{{ t('forecasts.adjusted') }}</span>
          </td>
          <td class="num">{{ percent(row.attainment) }}</td>
        </tr></tbody>
      </table>
    </div>
    <p v-else-if="!state.loading && !state.error" role="status">{{ t('forecasts.empty') }}</p>
    <p v-if="state.rows.some(r => forecastCategories.some(c => r.adjusted[c]))">{{ t('forecasts.adjustedNote') }}</p>
    <LoadingSpinner v-if="state.loading && state.rows.length" inline />
    <AppModal ref="modal" :title="detailTitle" :busy="state.busy" :error="state.actionError" :dirty="state.dirty" @close="closeDetail">
      <template v-if="state.detail">
        <p v-if="state.detailError" class="p-error" role="alert"><RequestError :code="state.detailError" bare /></p>
        <LoadingSpinner v-if="state.detailLoading" />
        <template v-else-if="!state.detailError">
          <div v-if="state.detail.opportunities.length" class="p-table-wrap">
            <table>
              <caption>{{ t('forecasts.opportunities') }}</caption>
              <thead><tr><th scope="col">{{ t('forecasts.opportunity') }}</th><th scope="col">{{ t('forecasts.account') }}</th><th scope="col">{{ t('forecasts.owner') }}</th>
                <th scope="col">{{ t('forecasts.stage') }}</th><th scope="col">{{ t('forecasts.closeDate') }}</th><th scope="col" class="num">{{ t('forecasts.amount') }}</th></tr></thead>
              <tbody><tr v-for="o in state.detail.opportunities" :key="o.id">
                <th scope="row"><RouterLink :to="`/r/Opportunity/${encodeURIComponent(o.id)}`"><bdi>{{ o.name }}</bdi></RouterLink></th>
                <td><bdi>{{ o.account }}</bdi></td><td><bdi>{{ o.owner }}</bdi></td><td><bdi>{{ o.stage }}</bdi></td><td>{{ day(o.closeDate) }}</td>
                <td class="num">{{ money(o.amount, o.currency) }}</td>
              </tr></tbody>
            </table>
          </div>
          <p v-else>{{ t('forecasts.noOpportunities') }}</p>
          <p v-if="state.detail.partial">{{ t('forecasts.partial', { count: opportunityLimit }) }}</p>
          <p v-if="otherCurrency">{{ t('forecasts.otherCurrency', { currency: state.currency }) }}</p>
        </template>
        <form v-if="state.detail.canAdjust" class="adjust" @submit.prevent="save">
          <h3>{{ t('forecasts.adjustTitle') }}</h3>
          <p>{{ t('forecasts.adjustHint') }}</p>
          <p><label :for="`${id}-amount`">{{ t('forecasts.adjustedAmount', { currency: state.currency }) }}</label>
            <input :id="`${id}-amount`" v-model="state.amount" type="text" inputmode="decimal" autocomplete="off" dir="ltr" :disabled="state.busy"></p>
          <p><label :for="`${id}-note`">{{ t('forecasts.note') }}</label>
            <input :id="`${id}-note`" v-model="state.note" type="text" maxlength="255" autocomplete="off" :disabled="state.busy"></p>
        </form>
        <p v-else-if="state.detail.adjustment">{{ t('forecasts.adjustedByOther', { amount: money(state.detail.adjustment.amount) }) }}<template
          v-if="state.detail.adjustment.note">{{ ' ' }}<bdi>{{ state.detail.adjustment.note }}</bdi></template></p>
      </template>
      <template #footer>
        <button v-if="state.detail?.canAdjust" type="button" :disabled="state.busy" @click="save">{{ t('forecasts.saveAdjustment') }}</button>
        <button v-if="state.detail?.canAdjust && state.detail.adjustment" type="button" :disabled="state.busy" @click="askRemove">{{ t('forecasts.removeAdjustment') }}</button>
        <button type="button" :disabled="state.busy" @click="closeDetail">{{ t('action.close') }}</button>
      </template>
    </AppModal>
    <AppModal ref="confirm" :title="t('forecasts.removeTitle')" :busy="state.busy" :error="state.actionError" initial-focus="[data-initial]" @close="confirm?.close()">
      <p>{{ t('forecasts.removeConfirm', { name: state.detail?.row.user.name ?? '' }) }}</p>
      <template #footer>
        <button type="button" data-initial :disabled="state.busy" @click="confirm?.close()">{{ t('action.cancel') }}</button>
        <button type="button" class="p-danger" :disabled="state.busy" @click="remove">{{ t('forecasts.removeAdjustment') }}</button>
      </template>
    </AppModal>
  </section>
</template>
<style scoped>
th, td { text-align: start; }
th[scope="row"] { font-weight: normal; }
.num { text-align: end; font-variant-numeric: tabular-nums; }
.controls { display: flex; flex-wrap: wrap; gap: 1rem 2rem; align-items: center; margin-block: 1rem; }
.controls [role="group"] { display: flex; gap: .5rem; align-items: center; }
.controls [aria-pressed="true"] { font-weight: 700; text-decoration: underline; }
.amount { background: none; border: 0; padding: 0; color: inherit; font: inherit; text-decoration: underline; cursor: pointer; }
.adjust p { display: grid; gap: .25rem; margin: 0 0 .75rem; }
</style>
