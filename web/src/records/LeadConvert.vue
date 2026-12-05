<script setup lang="ts">
import { reactive, watch, onBeforeUnmount, nextTick } from 'vue';
import { updatePage } from '../app/route-guard';
import { LeadConvertState } from './lead-convert-state.ts';
import LeadConvertForm from './LeadConvertForm.vue';
const props = defineProps<{ id: string }>();
const state = reactive(new LeadConvertState());
watch(() => props.id, async id => { await state.load(id); await nextTick(); updatePage(); }, { immediate: true });
onBeforeUnmount(() => state.cancel());
</script>
<template><LeadConvertForm :state="state" /></template>
