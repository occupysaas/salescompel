<script setup lang="ts">
import { errorKey, isErrorCode, unknownCode } from '../error-messages.ts';
import { computed, ref, useId, onBeforeUnmount } from 'vue';
import { t } from '../i18n';
import AppModal from '../app/AppModal.vue';
import { closeChoices, stageErrorLocation, type Stage } from './path-state.ts';
const props = defineProps<{ stages: Stage[]; labels?: { value: string; label: string }[]; busy: boolean; error?: string }>();
const emit = defineEmits<{ confirm: [stage: string]; open: []; close: [] }>();
const choices = computed(() => closeChoices(props.stages, props.labels));
const selected = ref('');
const isOpen = ref(false);
const modal = ref<InstanceType<typeof AppModal>>();
const titleId = useId();
let opener: HTMLElement | null = null;
const dialogError = computed(() => stageErrorLocation(props.error ?? '', isOpen.value) === 'dialog'
  ? (props.error === 'record.editDenied' ? t(props.error) : isErrorCode(props.error ?? '') ? t(errorKey(props.error ?? '')) : props.error) : undefined);
// D59-03: an unknown code shows the generic sentence and then the code.
const dialogCode = computed(() => dialogError.value === undefined ? undefined : unknownCode(props.error));
function open() {
  selected.value = choices.value[0]?.ApiName ?? '';
  opener = document.activeElement as HTMLElement;
  emit('open');
  modal.value?.open(); isOpen.value = true;
}
function close(): boolean {
  if (!isOpen.value) return false;
  modal.value?.close();
  isOpen.value = false; emit('close');
  return !!opener?.isConnected;
}
onBeforeUnmount(() => {
  if (!isOpen.value) return;
  isOpen.value = false; emit('close');
});
defineExpose({ open, close });
</script>
<template>
  <AppModal ref="modal" :title="t('path.closeTitle')" :busy="busy" :error="dialogError" :error-code="dialogCode" initial-focus="[data-initial]" @close="close">
    <form :id="titleId" @submit.prevent="emit('confirm', selected)">
      <label v-for="stage in choices" :key="stage.ApiName">
        <input v-model="selected" type="radio" :name="titleId" :value="stage.ApiName" :disabled="busy" />
        {{ t(stage.IsWon ? 'path.closeWon' : 'path.closeLost') }}: <bdi>{{ stage.MasterLabel }}</bdi>
      </label>
    </form>
    <template #footer>
      <button type="button" data-initial :disabled="busy" @click="close">{{ t('path.cancel') }}</button>
      <button type="submit" :form="titleId" :disabled="busy || !choices.some(s => s.ApiName === selected)">{{ t('path.save') }}</button>
    </template>
  </AppModal>
</template>
<style scoped>
label { display: block; margin-block: 1rem; }
</style>
