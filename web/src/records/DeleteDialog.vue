<script setup lang="ts">
import { ref } from 'vue';
import { t } from '../i18n';
import AppModal from '../app/AppModal.vue';
defineProps<{ busy: boolean }>();
const emit = defineEmits<{ confirm: [] }>();
const modal = ref<InstanceType<typeof AppModal>>();
function open() { modal.value?.open(); }
function close() { modal.value?.close(); }
defineExpose({ open, close });
</script>
<template>
  <AppModal ref="modal" :title="t('action.delete')" :busy="busy" initial-focus="[data-initial]" @close="close">
    <p>{{ t('record.deleteConfirm') }}</p>
    <p>{{ t('record.deleteRecycleNote') }}</p>
    <template #footer>
      <button type="button" data-initial :disabled="busy" @click="close">{{ t('action.cancel') }}</button>
      <button type="button" class="p-danger" :disabled="busy" @click="emit('confirm')">{{ t('action.confirm') }}</button>
    </template>
  </AppModal>
</template>
