<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import LoadingSpinner from '../app/LoadingSpinner.vue';
import PersonIndicator from './PersonIndicator.vue';
import { lookupOptions } from './lookup-options.ts';
import { recordId } from './layout.ts';

type Option = { id: string; name: string; person?: boolean };
const props = defineProps<{ id: string; target?: string; text: string; options: Option[] }>();
const matches = ref<Option[]>([]);
const loading = ref(false);
const suggestions = computed(() => {
  const unique = new Map(props.options.map(o => [o.id, o]));
  for (const row of matches.value) unique.set(row.id, row);
  return [...unique.values()];
});

watch([() => props.target, () => props.text.trim(), () => props.options.length],
  ([target, term, count], _, cleanup) => {
    matches.value = [];
    loading.value = false;
    // A price book determines both the allowed entries and their prices.
    if (!target || target === 'PricebookEntry' || (count > 0 && count < 200)
      || term.length < 2 || recordId.test(term)) return;
    let current = true;
    const timer = setTimeout(async () => {
      loading.value = true;
      const rows = await lookupOptions(target, term);
      if (current) {
        matches.value = rows;
        loading.value = false;
      }
    }, 250);
    cleanup(() => { current = false; clearTimeout(timer); });
  });
</script>
<template>
  <datalist :id="id" :aria-busy="loading">
    <option v-for="option in suggestions" :key="option.id" :value="option.id">
      {{ option.name }}<PersonIndicator v-if="option.person" text-only />
    </option>
  </datalist>
  <LoadingSpinner v-if="loading" inline />
</template>
