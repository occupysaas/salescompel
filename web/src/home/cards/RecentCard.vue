<script setup lang="ts">
import { computed } from 'vue';
import { t } from '../../i18n';
import HomeCard from '../HomeCard.vue';
import HomeList from '../HomeList.vue';
import type { Home } from '../use-home.ts';
import { rowsOf } from '../home-shape.ts';
const props = defineProps<{ home: Home }>();
const groups = computed(() => (['Contact', 'Account'] as const).map(type => ({
  type, label: t(type === 'Contact' ? 'nav.contacts' : 'nav.accounts'), rows: rowsOf(props.home.state.cards.recent).filter(r => r.attributes?.type === type).slice(0, 5),
})).filter(g => g.rows.length));
</script>
<template>
  <HomeCard :title="t('home.recent')" :result="home.state.cards.recent" @retry="home.state.retry('recent')">
    <p v-if="!groups.length" role="status">{{ t('home.noRecent') }}</p>
    <div v-else class="groups">
      <div v-for="group in groups" :key="group.type">
        <h3>{{ group.label }}</h3>
        <HomeList :rows="group.rows" empty="" v-slot="{ row }"><RouterLink :to="`/r/${group.type}/${row.Id}`"><bdi>{{ row.Name }}</bdi></RouterLink></HomeList>
      </div>
    </div>
  </HomeCard>
</template>
<style scoped>
.groups { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 12rem), 1fr)); gap: 1.5rem; }
h3 { margin: 0; font-size: .85rem; color: var(--p-muted); }
</style>
