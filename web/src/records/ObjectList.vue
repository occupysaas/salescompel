<script setup lang="ts">
import { reactive, watch, onBeforeUnmount } from 'vue';
import { ObjectListState } from './list-state.ts';
import ObjectListView from './ObjectListView.vue';
const props = defineProps<{ object: string }>();
const state = reactive(new ObjectListState());
watch(() => props.object, object => { void state.open(object); }, { immediate: true });
onBeforeUnmount(() => state.cancel());
</script>
<template><ObjectListView :state="state" /></template>
