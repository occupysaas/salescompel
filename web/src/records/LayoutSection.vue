<script setup lang="ts">
import { ref, useId } from 'vue';
import type { Description, RecordData } from '../api.ts';
import type { ViewSection } from './layout.ts';
import FieldValue from './FieldValue.vue';
import { t } from '../i18n';
defineProps<{ section: ViewSection; description: Description; record: RecordData; currency: string; calculating?: string[] }>();
const expanded = ref(true);
const bodyId = useId();
</script>
<template>
  <section class="p-panel">
    <h3 v-if="section.useHeading"><button :aria-expanded="expanded" :aria-controls="bodyId" @click="expanded = !expanded"><bdi>{{ section.heading }}</bdi></button></h3>
    <div :id="bodyId" v-show="!section.useHeading || expanded">
      <div v-for="(row, index) in section.rows" :key="index" class="layout-row" :style="{ gridTemplateColumns: `repeat(${section.columns}, minmax(0, 1fr))` }">
        <div v-for="(item, itemIndex) in row" :key="itemIndex">
          <dl v-for="field in description.fields.filter(f => item.fields.includes(f.name)).sort((a, b) => item.fields.indexOf(a.name) - item.fields.indexOf(b.name))" :key="field.name">
            <dt><bdi>{{ field.label ?? item.label ?? field.name }}</bdi></dt>
            <dd><FieldValue :object="description.name" :record="record" :field="field" :currency="currency" /><span v-if="calculating?.includes(field.name)" class="calculating"> {{ t('field.calculating') }}</span></dd>
          </dl>
        </div>
      </div>
    </div>
  </section>
</template>
<style scoped>
.layout-row { display: grid; gap: 1rem; }
dd { margin-inline-start: 0; white-space: pre-line; overflow-wrap: anywhere; }
.calculating { margin-inline-start: .5em; color: var(--p-muted); font-size: .875em; }
@media (max-width: 40rem) { .layout-row { grid-template-columns: minmax(0, 1fr) !important; } }
</style>
