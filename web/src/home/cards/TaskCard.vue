<script setup lang="ts">
import { t } from '../../i18n';
import HomeCard from '../HomeCard.vue';
import HomeList from '../HomeList.vue';
import type { Home } from '../use-home.ts';
import { rowsOf } from '../home-shape.ts';
defineProps<{ home: Home }>();
</script>
<template>
  <HomeCard :title="t('home.tasks')" :result="home.state.cards.tasks" @retry="home.state.retry('tasks')">
    <HomeList :rows="rowsOf(home.state.cards.tasks)" :empty="t('home.noTasks')" more="/o/Task" v-slot="{ row }">
      <RouterLink :to="`/r/Task/${row.Id}`"><bdi>{{ row.Subject || t('home.noSubject') }}</bdi></RouterLink>
      <div class="p-home-meta"><bdi>{{ home.format.date(row.ActivityDate) }}</bdi><strong v-if="row.ActivityDate < home.today.value">{{ t('home.overdue') }}</strong></div>
    </HomeList>
  </HomeCard>
</template>
