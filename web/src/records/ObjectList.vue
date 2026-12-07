<script setup lang="ts">
import { reactive, ref, watch, onBeforeUnmount } from 'vue';
import { ObjectListState } from './list-state.ts';
import ObjectListView from './ObjectListView.vue';
import { onModalClosed } from '../app/route-modal.ts';
import { useModalLeaveGuard } from '../app/modal-leave-guard.ts';
const props = defineProps<{ object: string }>();
const state = reactive(new ObjectListState());
watch(() => props.object, object => { void state.open(object); }, { immediate: true });
// A closed modal may have changed records: reload in place, keeping the view, filters and scroll.
onModalClosed(() => { void state.refresh(); });
onBeforeUnmount(() => state.cancel());
// The list view editor is a modal addressed by the page's query; leaving with unsaved changes asks first.
const view = ref<InstanceType<typeof ObjectListView>>();
const { discard, closed } = useModalLeaveGuard({
  requestClose: async () => (await view.value?.requestClose()) ?? true,
  dirty: () => !!view.value?.dirty,
  close: async () => { await view.value?.closeEditor(); },
});
async function saved(id?: string) {
  await discard();
  await state.reloadViews(id);
  view.value?.focusToolbar();
}
</script>
<template><ObjectListView ref="view" :state="state" @editor-cancel="closed" @editor-saved="saved" /></template>
