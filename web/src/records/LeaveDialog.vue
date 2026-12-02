<script setup lang="ts">
import { ref, onBeforeUnmount, useId } from 'vue';
import { t } from '../i18n';
const dialog = ref<HTMLDialogElement>();
const keep = ref<HTMLButtonElement>();
const titleId = useId();
let opener: HTMLElement | null = null;
let resolve: ((leave: boolean) => void) | undefined;
function close(leave = false) {
  dialog.value?.close(); opener?.focus();
  resolve?.(leave); resolve = undefined;
}
function ask(): Promise<boolean> {
  if (resolve) close();
  opener = document.activeElement as HTMLElement;
  return new Promise(done => { resolve = done; dialog.value?.showModal(); keep.value?.focus(); });
}
function trap(event: KeyboardEvent) {
  if (event.key !== 'Tab') return;
  const buttons = Array.from(dialog.value?.querySelectorAll<HTMLButtonElement>('button') ?? []);
  const first = buttons[0], last = buttons.at(-1);
  if (event.shiftKey && document.activeElement === first) { event.preventDefault(); last?.focus(); }
  else if (!event.shiftKey && document.activeElement === last) { event.preventDefault(); first?.focus(); }
}
onBeforeUnmount(() => close());
defineExpose({ ask, close });
</script>
<template>
  <dialog ref="dialog" :aria-labelledby="titleId" @cancel.prevent="close()" @keydown="trap">
    <h2 :id="titleId">{{ t('form.unsavedTitle') }}</h2>
    <p>{{ t('form.unsavedHint') }}</p>
    <button ref="keep" type="button" @click="close()">{{ t('form.keepEditing') }}</button>
    <button type="button" @click="close(true)">{{ t('form.discard') }}</button>
  </dialog>
</template>
<style scoped>
dialog { color: inherit; background: var(--p-bg, Canvas); border: 1px solid currentColor; border-radius: .5rem; max-inline-size: 30rem; }
dialog::backdrop { background: rgb(0 0 0 / .45); }
</style>
