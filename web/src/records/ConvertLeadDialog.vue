<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, useId } from 'vue';
import type { Field } from '../api.ts';
import { t } from '../i18n';
import type { ConvertState } from './convert-state.ts';
import { dialogTabStops } from './path-state.ts';
import FieldInput from './FieldInput.vue';
const props = defineProps<{ state: Pick<ConvertState, keyof ConvertState> }>();
const emit = defineEmits<{ confirm: []; close: [] }>();
const dialog = ref<HTMLDialogElement>();
const form = ref<HTMLFormElement>();
const title = ref<HTMLElement>();
const problem = ref<HTMLElement>();
const uid = useId();
const field = (name: string, type: string, extra: Partial<Field> = {}): Field => ({ name, type, length: 0, nillable: false, createable: true, updateable: true, ...extra });
const accountField = field('accountId', 'reference');
const contactField = field('contactId', 'reference');
const nameField = computed(() => field('opportunityName', 'string', { length: 80, nillable: !props.state.nameRequired }));
const statusField = computed(() => field('convertedStatus', 'picklist', { picklistValues: props.state.statuses }));
// FieldInput reads display, locale and currency only for read-only values and numbers.
const editable = { readonly: false, creating: true, display: '', locale: '', currency: '' };
let opener: HTMLElement | null = null;
// The title gets the focus, so a screen reader starts there and a held Enter reaches no control.
function open() { opener = document.activeElement as HTMLElement; dialog.value?.showModal(); title.value?.focus(); }
// Also handles the native event: a browser can close the dialog although its cancel event was prevented.
function closed() { if (props.state.dialogOpen) emit('close'); }
function close() {
  if (!props.state.dialogOpen) return;
  dialog.value?.close(); closed();
  if (opener?.isConnected) opener.focus();
}
function dismiss() { if (!props.state.saving) close(); }
// Only the button converts. Enter in a field would submit a form, for example after a pasted ID, and a conversion can't be undone.
function convert() { if (form.value?.reportValidity()) emit('confirm'); }
function trap(event: KeyboardEvent) {
  if (event.key !== 'Tab') return;
  const controls = dialogTabStops(Array.from(dialog.value?.querySelectorAll<HTMLButtonElement | HTMLInputElement | HTMLSelectElement>('button, input, select') ?? []));
  const first = controls[0], last = controls.at(-1), active = document.activeElement;
  if (event.shiftKey && (active === first || active === title.value)) { event.preventDefault(); last?.focus(); }
  else if (!event.shiftKey && active === last) { event.preventDefault(); first?.focus(); }
}
async function focusError() {
  await nextTick();
  (dialog.value?.querySelector<HTMLElement>('[aria-invalid="true"]') ?? problem.value)?.focus();
}
onBeforeUnmount(() => { dialog.value?.close(); closed(); });
defineExpose({ open, close, focusError });
</script>
<template>
  <dialog ref="dialog" :aria-labelledby="`${uid}-title`" :aria-describedby="`${uid}-hint`" :aria-busy="state.loading || state.saving" @cancel.prevent="dismiss" @close="closed" @keydown="trap">
    <h2 :id="`${uid}-title`" ref="title" tabindex="-1">{{ t('convert.title') }}</h2>
    <p :id="`${uid}-hint`">{{ t('convert.hint') }}</p>
    <p v-if="state.error" ref="problem" class="p-error" role="alert" tabindex="-1"><template v-if="state.error.startsWith('convert.')">{{ t(state.error) }}</template>
      <template v-else>{{ t('state.error') }} <bdi dir="ltr">{{ state.error }}</bdi></template>
    </p>
    <p role="status">{{ state.loading ? t('state.loading') : state.saving ? t('convert.converting') : '' }}</p>
    <form ref="form" @submit.prevent>
      <fieldset>
        <legend>{{ t('convert.account') }}</legend>
        <label>
          <input type="radio" :name="`${uid}-account`" :checked="!state.existingAccount" :disabled="state.saving" @change="state.setExistingAccount(false)" />
          {{ t('convert.newAccount') }}: <bdi>{{ state.company }}</bdi>
        </label>
        <label>
          <input type="radio" :name="`${uid}-account`" :checked="state.existingAccount" :disabled="state.saving" @change="state.setExistingAccount(true)" />
          {{ t('convert.existingAccount') }}
        </label>
        <FieldInput v-if="state.existingAccount" v-bind="editable" :field="accountField" :label="t('convert.accountId')" :disabled="state.saving" :error="state.fieldErrors.accountId"
          :lookup-options="state.accounts" :model-value="state.accountId" @update:model-value="state.chooseAccount(String($event))" />
      </fieldset>
      <fieldset>
        <legend>{{ t('convert.contact') }}</legend>
        <label>
          <input type="radio" :name="`${uid}-contact`" :checked="!state.existingContact" :disabled="state.saving" @change="state.existingContact = false" />
          {{ t('convert.newContact') }}: <bdi>{{ state.name }}</bdi>
        </label>
        <label>
          <input type="radio" :name="`${uid}-contact`" :checked="state.existingContact" :disabled="state.saving || !state.existingAccount" @change="state.existingContact = true" />
          {{ t('convert.existingContact') }}
        </label>
        <FieldInput v-if="state.existingContact" v-bind="editable" :field="contactField" :label="t('convert.contactId')" :disabled="state.saving" :error="state.fieldErrors.contactId"
          :lookup-options="state.contacts" :model-value="state.contactId" @update:model-value="state.contactId = String($event)" />
      </fieldset>
      <fieldset :aria-describedby="state.createOpportunity && !state.nameRequired ? `${uid}-name` : undefined">
        <legend>{{ t('convert.opportunity') }}</legend>
        <label>
          <input v-model="state.createOpportunity" type="checkbox" :disabled="state.saving" />
          {{ t('convert.createOpportunity') }}
        </label>
        <template v-if="state.createOpportunity">
          <FieldInput v-bind="editable" :field="nameField" :label="t('convert.opportunityName')" :disabled="state.saving" :error="state.fieldErrors.opportunityName"
            :lookup-options="[]" :model-value="state.opportunityName" @update:model-value="state.opportunityName = String($event)" />
          <p v-if="!state.nameRequired" :id="`${uid}-name`">{{ t('convert.opportunityHint') }}</p>
        </template>
      </fieldset>
      <FieldInput v-bind="editable" :field="statusField" :label="t('convert.status')" :disabled="state.saving" :error="state.fieldErrors.convertedStatus"
        :lookup-options="[]" :model-value="state.status" @update:model-value="state.status = String($event)" />
      <button type="button" :disabled="state.saving" @click="dismiss">{{ t('action.cancel') }}</button>
      <button type="button" class="p-primary" :disabled="state.loading || state.saving || !state.status" @click="convert">{{ t('convert.open') }}</button>
    </form>
  </dialog>
</template>
<style scoped>
dialog { color: inherit; background: var(--p-bg, Canvas); border: 1px solid currentColor; border-radius: .5rem; max-inline-size: 36rem; overflow-wrap: anywhere; }
dialog::backdrop { background: rgb(0 0 0 / .45); }
fieldset { border: 1px solid var(--p-hair); padding: .5rem 1rem; margin-inline: 0; margin-block-end: 1rem; min-inline-size: 0; }
legend { font-weight: 700; }
form :deep(label) { margin-block: .75rem; }
form :deep(input), form :deep(select) {
  display: block; inline-size: 100%; padding: .75rem; margin-block-start: .5rem;
  border: 1px solid var(--p-rule); background: var(--p-bg); color: var(--p-ink); font: inherit;
}
input[type=radio], input[type=checkbox] { display: inline-block; inline-size: auto; padding: 0; margin: 0; margin-inline-end: .5rem; }
button + button { margin-inline-start: .5rem; }
</style>
