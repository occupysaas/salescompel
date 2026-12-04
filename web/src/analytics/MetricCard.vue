<script setup lang="ts">
import { formatMeasure } from './format.ts';
withDefaults(defineProps<{ value: string | null; locale: string; type?: string; currency?: string }>(), { type: 'double', currency: 'USD' });
</script>
<template><p class="metric"><bdi>{{ formatMeasure(value, type, locale, currency) }}</bdi></p></template>
<style scoped>
.metric { font-size: 2rem; font-variant-numeric: tabular-nums; overflow-wrap: anywhere; }
</style>
