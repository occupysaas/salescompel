<script setup lang="ts">
import { reactive, watch, onBeforeUnmount } from 'vue';
import { usePageUpdate } from '../app/page-update.ts';
import { LeadConvertState } from './lead-convert-state.ts';
import LeadConvertForm from './LeadConvertForm.vue';
const props = defineProps<{ id: string }>();
const state = reactive(new LeadConvertState());
const updatePage = usePageUpdate();
watch(() => props.id, async id => { await state.load(id); await updatePage(); }, { immediate: true });
onBeforeUnmount(() => state.cancel());
</script>
<template><LeadConvertForm :state="state" /></template>
