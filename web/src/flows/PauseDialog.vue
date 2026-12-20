<script setup lang="ts">
import { ref, useId } from 'vue';
import ModalShell from '../app/ModalShell.vue';
import { t } from '../i18n';
const emit = defineEmits<{ pause: [reason: string] }>();
const shell = ref<InstanceType<typeof ModalShell>>();
const id = useId(), reason = ref('');
function open() { reason.value = ''; shell.value?.open(); }
function pause() { shell.value?.close(); emit('pause', reason.value); }
defineExpose({ open });
</script>
<template>
  <ModalShell ref="shell" :title="t('screenFlow.pause')" @close="shell?.close()">
    <label :for="id">{{ t('screenFlow.reason') }}</label>
    <textarea :id="id" v-model="reason" maxlength="255" />
    <template #footer>
      <button type="button" @click="shell?.close()">{{ t('action.cancel') }}</button>
      <button class="p-primary" type="button" @click="pause">{{ t('screenFlow.pause') }}</button>
    </template>
  </ModalShell>
</template>
