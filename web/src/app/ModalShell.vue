<script setup lang="ts">
import RequestError from './RequestError.vue';
import { limitMessage } from '../records/errors.ts';
import { computed, ref, onBeforeUnmount, useId, useSlots } from 'vue';
import { t } from '../i18n';
import { TABBABLE, tabStops, wrapFocus } from './focus-trap.ts';

const props = withDefaults(defineProps<{ title: string; size?: 'standard' | 'full'; busy?: boolean; initialFocus?: string; error?: string; errorCode?: string; titleDetail?: string }>(), { size: 'standard' });
// Some dialogs pass the code as the message itself.
const limit = computed(() => [props.errorCode, props.error].find(code => limitMessage(code)));
const emit = defineEmits<{ close: [] }>();
const slots = useSlots();
const dialog = ref<HTMLDialogElement>(), body = ref<HTMLElement>(), closeButton = ref<HTMLButtonElement>();
const titleId = useId();
let opener: HTMLElement | null = null;

// Only this dialog's own rendered controls: not those of closed nested modals, nor hidden inputs.
// (getClientRects is missing in the unit test renderer; there everything counts as rendered.)
function stops(root: ParentNode | undefined) {
  const own = Array.from(root?.querySelectorAll<HTMLInputElement>(TABBABLE) ?? []).filter(el =>
    el.closest('dialog') === dialog.value && el.type !== 'hidden' && (!el.getClientRects || el.getClientRects().length > 0));
  return tabStops(own);
}
function open() {
  opener = document.activeElement as HTMLElement | null;
  dialog.value?.showModal();
  const target = (props.initialFocus ? dialog.value?.querySelector<HTMLElement>(props.initialFocus) : null) ?? stops(body.value)[0] ?? closeButton.value;
  target?.focus();
}
function close() {
  if (!dialog.value?.open) return;
  dialog.value.close();
  let target: HTMLElement | null = opener?.isConnected ? opener : document.querySelector<HTMLElement>('main h1');
  if (target && !opener?.isConnected && !target.hasAttribute('tabindex')) target.setAttribute('tabindex', '-1');
  target?.focus();
  opener = null;
}
function requestClose() { if (!props.busy) emit('close'); }
function focusClose() { closeButton.value?.focus(); }
function trap(event: KeyboardEvent) {
  if (event.key !== 'Tab') return;
  const next = wrapFocus(stops(dialog.value), document.activeElement, event.shiftKey);
  if (next) { event.preventDefault(); next.focus(); }
}
onBeforeUnmount(close);
defineExpose({ open, close, focusClose });
</script>
<template>
  <dialog ref="dialog" class="sc-modal" :class="size" :aria-labelledby="titleId" @cancel.prevent="requestClose" @keydown="trap">
    <header>
      <h2 :id="titleId" data-modal-title>{{ title }}<template v-if="titleDetail">{{ ' ' }}<bdi>{{ titleDetail }}</bdi></template></h2>
      <slot name="actions" />
      <button ref="closeButton" type="button" class="sc-modal-x" :aria-label="t('action.close')" :disabled="busy" @click="requestClose">&times;</button>
    </header>
    <div ref="body" class="sc-modal-body"><slot /></div>
    <p v-if="error" role="alert" class="p-error"><bdi v-if="!limit">{{ error }}</bdi><template v-if="errorCode && !limit">{{ ' ' }}<bdi dir="ltr">{{ errorCode }}</bdi></template><RequestError v-if="limit" :code="limit" /></p>
    <footer v-if="slots.footer"><slot name="footer" /></footer>
  </dialog>
</template>
<style scoped>
.sc-modal { color: inherit; background: var(--p-bg, Canvas); border: 1px solid currentColor; border-radius: .5rem; padding: 0; margin: auto; }
.sc-modal[open] { display: flex; flex-direction: column; }
.sc-modal.standard { inline-size: min(36rem, calc(100vw - 2rem)); max-block-size: calc(100vh - 2rem); }
.sc-modal.full { inline-size: calc(100vw - 2rem); block-size: calc(100vh - 2rem); }
.sc-modal::backdrop { background: rgb(0 0 0 / .45); }
.sc-modal header { display: flex; align-items: center; gap: .5rem; padding: .75rem 1rem; }
.sc-modal h2 { flex: 1; min-inline-size: 0; margin: 0; font-size: 1.125rem; overflow-wrap: anywhere; }
.sc-modal-body { flex: 1; overflow: auto; padding: 0 1rem 1rem; }
.sc-modal .p-error { margin: 0; padding: 0 1rem .5rem; }
.sc-modal footer { display: flex; justify-content: flex-end; gap: .5rem; padding: .75rem 1rem; border-top: 1px solid var(--p-hair, currentColor); }
</style>
