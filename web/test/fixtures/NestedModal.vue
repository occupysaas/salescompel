<script setup lang="ts">
import { ref } from 'vue';
import ModalShell from '../../src/app/ModalShell.vue';
import AppModal from '../../src/app/AppModal.vue';
// An open modal whose header and footer hold closed nested modals (as RecordPage and SalesPath do).
const shell = ref<InstanceType<typeof ModalShell>>();
defineExpose({ open: () => shell.value?.open() });
</script>
<template>
  <ModalShell ref="shell" title="Outer">
    <template #actions><AppModal title="Before"><button type="button">Inside before</button></AppModal></template>
    <input type="hidden" name="token">
    <input name="first">
    <template #footer>
      <button type="button" data-last>Last</button>
      <AppModal title="After"><button type="button">Inside after</button></AppModal>
    </template>
  </ModalShell>
</template>
