<script setup lang="ts">
import { reactive, watch, onBeforeUnmount } from 'vue';
import { t } from '../i18n';
import type { RelatedList } from './metadata.ts';
import { RelatedState } from './related-state.ts';
import RelatedTable from './RelatedTable.vue';
const props = defineProps<{ object: string; id: string; related: RelatedList }>();
const state = reactive(new RelatedState());
watch(() => [props.object, props.id, props.related.name], () => { void state.open(props.object, props.id, props.related.name, 5); }, { immediate: true });
onBeforeUnmount(() => state.cancel());
</script>
<template>
  <section v-if="!state.notFound" class="p-panel">
    <div class="p-title"><h2><bdi>{{ related.label }}</bdi></h2>
      <RouterLink v-if="state.description?.createable" :to="`/o/${encodeURIComponent(related.sobject)}/new?parent=${related.field}:${id}`">{{ t('action.new') }}</RouterLink>
    </div>
    <RelatedTable :state="state" />
    <RouterLink :to="`/r/${encodeURIComponent(object)}/${id}/related/${encodeURIComponent(related.name)}`">{{ t('record.viewAll') }}</RouterLink>
  </section>
</template>
