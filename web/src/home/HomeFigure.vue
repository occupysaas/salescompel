<script setup lang="ts">
import HomeCard from './HomeCard.vue';
import type { CardResult } from './home-api.ts';
defineProps<{ title: string; to?: string; result?: CardResult; value: string; note?: string }>();
defineEmits<{ retry: [] }>();
</script>
<template>
  <HomeCard :title="title" :to="to" :result="result" @retry="$emit('retry')">
    <p class="figure"><bdi>{{ value }}</bdi></p>
    <p v-if="note" class="note">{{ note }}</p>
  </HomeCard>
</template>
<style scoped>
.figure { margin: 0; font-size: 1.9rem; font-weight: 700; line-height: 1.2; overflow-wrap: anywhere; }
.note { margin: .25rem 0 0; color: var(--p-muted); }
</style>
