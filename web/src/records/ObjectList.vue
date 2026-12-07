<script setup lang="ts">
import { reactive, watch, onBeforeUnmount } from 'vue';
import { ObjectListState } from './list-state.ts';
import ObjectListView from './ObjectListView.vue';
import { onModalClosed } from '../app/route-modal.ts';
const props = defineProps<{ object: string }>();
const state = reactive(new ObjectListState());
watch(() => props.object, object => { void state.open(object); }, { immediate: true });
// A closed modal may have changed records: reload in place, keeping the view, filters and scroll.
onModalClosed(() => { void state.refresh(); });
onBeforeUnmount(() => state.cancel());
</script>
<template><ObjectListView :state="state" /></template>
