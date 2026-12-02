<script setup lang="ts">
import { ref, onBeforeUnmount, useId } from 'vue';
import { t } from '../i18n';
defineProps<{ busy: boolean }>();
const emit = defineEmits<{ confirm: [] }>();
const dialog = ref<HTMLDialogElement>();
const cancel = ref<HTMLButtonElement>();
const titleId = useId();
let opener: HTMLElement | null = null;
function open() {
  opener = document.activeElement as HTMLElement;
  dialog.value?.showModal();
  cancel.value?.focus();
}
function trap(event: KeyboardEvent) {
  if (event.key !== 'Tab') return;
  const buttons = Array.from(dialog.value?.querySelectorAll<HTMLButtonElement>('button:not(:disabled)') ?? []);
  const first = buttons[0], last = buttons.at(-1);
  if (event.shiftKey && document.activeElement === first) { event.preventDefault(); last?.focus(); }
  else if (!event.shiftKey && document.activeElement === last) { event.preventDefault(); first?.focus(); }
}
function close() { dialog.value?.close(); opener?.focus(); }
onBeforeUnmount(() => dialog.value?.close());
defineExpose({ open, close });
</script>
<template>
  <dialog ref="dialog" :aria-labelledby="titleId" @cancel.prevent="close" @keydown="trap">
    <h2 :id="titleId">{{ t('action.delete') }}</h2>
    <p>{{ t('record.deleteConfirm') }}</p>
    <button ref="cancel" @click="close">{{ t('action.cancel') }}</button>
    <button :disabled="busy" @click="emit('confirm')">{{ t('action.confirm') }}</button>
  </dialog>
</template>
<style scoped>
dialog { color: inherit; background: var(--p-bg, Canvas); border: 1px solid currentColor; border-radius: .5rem; max-inline-size: 30rem; }
dialog::backdrop { background: rgb(0 0 0 / .45); }
</style>
