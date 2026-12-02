<script setup lang="ts">
import { computed, ref, useId, onBeforeUnmount } from 'vue';
import { t } from '../i18n';
import { closeChoices, dialogTabStops, stageErrorLocation, type Stage } from './path-state.ts';
const props = defineProps<{ stages: Stage[]; labels?: { value: string; label: string }[]; busy: boolean; error?: string }>();
const emit = defineEmits<{ confirm: [stage: string]; open: []; close: [] }>();
const choices = computed(() => closeChoices(props.stages, props.labels));
const selected = ref('');
const isOpen = ref(false);
const dialog = ref<HTMLDialogElement>();
const cancel = ref<HTMLButtonElement>();
const titleId = useId();
let opener: HTMLElement | null = null;
function open() {
  selected.value = choices.value[0]?.ApiName ?? '';
  opener = document.activeElement as HTMLElement;
  emit('open');
  dialog.value?.showModal(); isOpen.value = true; cancel.value?.focus();
}
function closed() {
  if (!isOpen.value) return;
  isOpen.value = false; emit('close');
}
function close(): boolean {
  if (!isOpen.value) return false;
  dialog.value?.close(); closed();
  if (!opener?.isConnected) return false;
  opener.focus(); return true;
}
function trap(event: KeyboardEvent) {
  if (event.key !== 'Tab') return;
  const controls = dialogTabStops(Array.from(dialog.value?.querySelectorAll<HTMLInputElement | HTMLButtonElement>('button, input') ?? []));
  const first = controls[0], last = controls.at(-1);
  if (event.shiftKey && document.activeElement === first) { event.preventDefault(); last?.focus(); }
  else if (!event.shiftKey && document.activeElement === last) { event.preventDefault(); first?.focus(); }
}
onBeforeUnmount(() => {
  dialog.value?.close(); isOpen.value = false; emit('close');
});
defineExpose({ open, close });
</script>
<template>
  <dialog ref="dialog" :aria-labelledby="titleId" @cancel.prevent="close" @close="closed" @keydown="trap">
    <h2 :id="titleId">{{ t('path.closeTitle') }}</h2>
    <p v-if="stageErrorLocation(error ?? '', isOpen) === 'dialog'" role="alert">{{ error === 'record.editDenied' ? t(error) : error }}</p>
    <form @submit.prevent="emit('confirm', selected)">
      <label v-for="stage in choices" :key="stage.ApiName">
        <input v-model="selected" type="radio" :name="titleId" :value="stage.ApiName" :disabled="busy" />
        {{ t(stage.IsWon ? 'path.closeWon' : 'path.closeLost') }}: <bdi>{{ stage.MasterLabel }}</bdi>
      </label>
      <button ref="cancel" type="button" @click="close">{{ t('path.cancel') }}</button>
      <button type="submit" :disabled="busy || !choices.some(s => s.ApiName === selected)">{{ t('path.save') }}</button>
    </form>
  </dialog>
</template>
<style scoped>
dialog { color: inherit; background: var(--p-bg, Canvas); border: 1px solid currentColor; border-radius: .5rem; max-inline-size: 30rem; }
dialog::backdrop { background: rgb(0 0 0 / .45); }
label { display: block; margin-block: 1rem; }
</style>
