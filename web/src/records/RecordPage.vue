<script setup lang="ts">
import { reactive, watch, onBeforeUnmount, nextTick } from 'vue';
import { updatePage } from '../app/route-guard';
import { RecordState } from './record-state.ts';
import RecordView from './RecordView.vue';
const props = defineProps<{ object: string; id: string }>();
const state = reactive(new RecordState());
watch(() => [props.object, props.id], async () => {
  await state.open(props.object, props.id); await nextTick(); updatePage();
}, { immediate: true });
onBeforeUnmount(() => state.cancel());
</script>
<template><RecordView :state="state" /></template>
