<script setup lang="ts">
// One measure as columns (months, weeks) or horizontal bars (names), in one color and so without a legend. The same
// numbers are available as a table. Logical properties mirror it in right-to-left languages.
import { computed, ref } from 'vue';
import { t } from '../i18n';
import type { Point } from './home-shape.ts';
import { isEmpty, shares } from './chart-layout.ts';
const props = defineProps<{
  title: string; kind: 'columns' | 'bars'; points: Point[];
  /** What the points and the values are, for the table's headings. */
  axis: string; measure: string;
  label: (point: Point) => string;
  format: (value: number) => string;
  /** A shorter value for over the largest column. */
  short?: (value: number) => string;
  /** A second line for a bar, such as how many records it holds. */
  note?: (point: Point) => string;
  /** Starts as a table. */
  table?: boolean;
}>();
const asTable = ref(props.table === true);
const empty = computed(() => isEmpty(props.points));
const lengths = computed(() => shares(props.points));
const largest = computed(() => lengths.value.indexOf(100));
</script>
<template>
  <p v-if="empty" role="status">{{ t('home.chartEmpty') }}</p>
  <figure v-else :aria-label="title">
    <table v-if="asTable">
      <caption class="p-sr-only">{{ title }}</caption>
      <thead><tr><th scope="col">{{ axis }}</th><th scope="col" class="number">{{ measure }}</th></tr></thead>
      <tbody><tr v-for="(point, i) in points" :key="i"><th scope="row"><bdi>{{ label(point) }}</bdi></th><td class="number"><bdi>{{ format(point.value) }}</bdi></td></tr></tbody>
    </table>
    <ol v-else-if="kind === 'columns'" class="columns">
      <li v-for="(point, i) in points" :key="i">
        <div class="plot" tabindex="0" role="img" :aria-label="t('home.labelValue', { label: label(point), value: format(point.value) })">
          <bdi v-if="i === largest" class="top">{{ (short ?? format)(point.value) }}</bdi>
          <span class="fill" :style="{ blockSize: `${lengths[i]}%` }"></span>
          <span class="tip" :class="{ late: i >= points.length / 2 }" aria-hidden="true"><strong><bdi>{{ format(point.value) }}</bdi></strong> <bdi>{{ label(point) }}</bdi></span>
        </div>
        <bdi class="name" aria-hidden="true">{{ label(point) }}</bdi>
      </li>
    </ol>
    <ol v-else class="bars">
      <li v-for="(point, i) in points" :key="i">
        <bdi class="name">{{ label(point) }}</bdi>
        <span class="track" aria-hidden="true"><span class="fill" :style="{ inlineSize: `${lengths[i]}%` }"></span></span>
        <span class="value"><bdi>{{ format(point.value) }}</bdi><small v-if="note">{{ note(point) }}</small></span>
      </li>
    </ol>
    <button type="button" class="toggle" :aria-pressed="asTable" @click="asTable = !asTable">{{ t('home.showTable') }}</button>
  </figure>
</template>
<style scoped>
figure { margin: 0; display: flex; flex-direction: column; gap: 1rem; }
ol { list-style: none; margin: 0; padding: 0; }
.columns { display: flex; }
.columns li { flex: 1 1 0; min-inline-size: 0; text-align: center; }
.plot { position: relative; block-size: 11rem; padding-block-start: 1.75rem; box-sizing: border-box; display: flex; flex-direction: column; justify-content: flex-end; align-items: center; border-block-end: 1px solid var(--p-hair); }
.columns .fill { flex: none; inline-size: min(1.5rem, calc(100% - 2px)); border-radius: 4px 4px 0 0; }
.fill { display: block; background: var(--p-chart); }
.top { font-size: 12px; line-height: 1.5; white-space: nowrap; }
.columns .name { display: block; padding-block-start: .4rem; font-size: 12px; color: var(--p-muted); }
.plot:is(:hover, :focus-visible) .fill { opacity: .8; }
.tip { display: none; position: absolute; z-index: 1; inset-block-start: 0; inset-inline-start: 0; padding: .3rem .6rem; background: var(--p-ink); color: var(--p-bg); font-size: 12px; white-space: nowrap; pointer-events: none; }
.tip.late { inset-inline: auto 0; }
.plot:is(:hover, :focus-visible) .tip { display: block; }
.bars { display: grid; gap: .6rem; }
.bars li { display: grid; grid-template-columns: minmax(0, 9rem) minmax(0, 1fr) auto; gap: .75rem; align-items: center; }
.bars .name { overflow-wrap: anywhere; }
.track { block-size: 1rem; border-inline-start: 1px solid var(--p-hair); }
.track .fill { block-size: 100%; border-start-end-radius: 4px; border-end-end-radius: 4px; }
.value { text-align: end; }
.value small { display: block; color: var(--p-muted); }
td, tbody th { padding: .5rem .75rem; }
tbody th { background: none; color: inherit; font: inherit; letter-spacing: normal; text-transform: none; }
.number { text-align: end; }
.toggle { align-self: flex-end; }
.toggle[aria-pressed="true"] { font-weight: 700; }
@media (forced-colors: active) { .fill { background: CanvasText; forced-color-adjust: none; } }
</style>
