<script setup lang="ts">
import { reactive, watch, onBeforeUnmount } from 'vue';
import { t } from '../i18n';
import { usePageUpdate } from '../app/page-update.ts';
import NotFound from '../app/NotFound.vue';
import { RelatedState } from './related-state.ts';
import RelatedTable from './RelatedTable.vue';
import { onModalClosed } from '../app/route-modal.ts';
const props = defineProps<{ object: string; id: string; relationship: string }>();
const state = reactive(new RelatedState());
const updatePage = usePageUpdate();
watch(() => [props.object, props.id, props.relationship], async () => {
  await state.open(props.object, props.id, props.relationship); await updatePage();
}, { immediate: true });
onModalClosed(() => { void state.refresh(); });
onBeforeUnmount(() => state.cancel());
</script>
<template>
  <NotFound v-if="state.notFound" />
  <section v-else>
    <div class="p-title"><h1 tabindex="-1"><bdi>{{ state.related?.label ?? t('state.loading') }}</bdi></h1>
      <RouterLink v-if="state.related && state.description?.createable" :to="`/o/${encodeURIComponent(state.related.sobject)}/new?parent=${state.related.field}:${id}`">{{ t('action.new') }}</RouterLink>
    </div>
    <RouterLink :to="`/r/${encodeURIComponent(object)}/${id}`">{{ t('record.back') }}</RouterLink>
    <RelatedTable :state="state" />
  </section>
</template>
