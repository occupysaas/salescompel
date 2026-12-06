<script setup lang="ts">
import { ref, reactive, watch, onBeforeUnmount, nextTick } from 'vue';
import { updatePage } from '../app/route-guard';
import { RecordState } from './record-state.ts';
import RecordView from './RecordView.vue';
import { describe } from './metadata.ts';
import AddToCampaign from './AddToCampaign.vue';
const canAdd = ref(false);
const props = defineProps<{ object: string; id: string }>();
const state = reactive(new RecordState());
watch(() => props.object, async (object, _, onCleanup) => {
  let current = true;
  onCleanup(() => { current = false; });
  canAdd.value = false;
  if (object !== 'Lead' && object !== 'Contact') return;
  const member = await describe('CampaignMember').catch(() => null);
  if (current) canAdd.value = !!member?.createable;
}, { immediate: true });
watch(() => [props.object, props.id], async () => {
  await state.open(props.object, props.id); await nextTick(); updatePage();
}, { immediate: true });
onBeforeUnmount(() => state.cancel());
</script>
<template><RecordView :state="state">
  <AddToCampaign v-if="canAdd && state.description && (object === 'Lead' || object === 'Contact')" :key="object + id" :object="object" :id="id" @saved="state.refresh()" />
</RecordView></template>
