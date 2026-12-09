<script setup lang="ts">
import { ref } from 'vue';
import { t } from '../i18n';
import AppModal from '../app/AppModal.vue';
defineProps<{ busy: boolean; count: number }>();
const emit = defineEmits<{ confirm: [] }>();
const modal = ref<InstanceType<typeof AppModal>>();
function open() { modal.value?.open(); }
function close() { modal.value?.close(); }
defineExpose({ open, close });
</script>
<template>
  <AppModal ref="modal" :title="t('recycleBin.emptyTitle')" :busy="busy" initial-focus="[data-initial]" @close="close">
    <p>{{ t('recycleBin.emptyConfirm', { count }) }}</p>
    <template #footer>
      <button type="button" data-initial :disabled="busy" @click="close">{{ t('action.cancel') }}</button>
      <button type="button" class="p-danger" :disabled="busy" @click="emit('confirm')">{{ t('recycleBin.emptyAction') }}</button>
    </template>
  </AppModal>
</template>
