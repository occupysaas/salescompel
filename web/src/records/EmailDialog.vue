<script setup lang="ts">
import { computed, ref, useId } from 'vue';
import { t } from '../i18n';
import AppModal from '../app/AppModal.vue';
import { ApiError } from '../api.ts';
import { errorKey, unknownCode } from '../error-messages.ts';
import { errorCode } from './errors.ts';
import { emailDefaults, sendEmail, type EmailForm } from './email-state.ts';

const props = defineProps<{ object: string; id: string; email?: string }>();
const emit = defineEmits<{ sent: [] }>();
const modal = ref<InstanceType<typeof AppModal>>();
const formId = useId();
const addresses = ['to', 'cc', 'bcc'] as const;
const blank = (): EmailForm => ({ to: '', cc: '', bcc: '', subject: '', body: '' });
const form = ref<EmailForm>(blank()), start = ref<EmailForm>(blank());
const sending = ref(false), error = ref(''), code = ref<string>();
const dirty = computed(() => (['to', 'cc', 'bcc', 'subject', 'body'] as const).some(k => form.value[k] !== start.value[k]));
const ids = Object.fromEntries(['to', 'cc', 'bcc', 'subject', 'body'].map(f => [f, `${formId}-${f}`]));

function open() {
  form.value = { ...blank(), ...emailDefaults(props.object, { Id: props.id, Email: props.email }) };
  start.value = { ...form.value };
  error.value = ''; code.value = undefined;
  modal.value?.open();
}
function set(field: 'to' | 'cc' | 'bcc' | 'subject' | 'body', event: Event) { form.value[field] = (event.target as HTMLInputElement).value; }
function close() { if (!sending.value) modal.value?.close(); }
async function send() {
  if (sending.value) return;
  sending.value = true; error.value = ''; code.value = undefined;
  try {
    await sendEmail(form.value);
    sending.value = false;
    modal.value?.close();
    emit('sent');
  } catch (e) {
    const c = errorCode(e);
    // The server's reason for refusing a send (a bad address, the daily allowance) is shown as it came.
    if (e instanceof ApiError && e.message !== e.code && !c.startsWith('REQUEST_LIMIT_EXCEEDED')) error.value = e.message;
    else { error.value = c.startsWith('REQUEST_LIMIT_EXCEEDED') ? c : t(errorKey(c)); code.value = unknownCode(c); }
  } finally { sending.value = false; }
}
defineExpose({ open });
</script>
<template>
  <AppModal ref="modal" :title="t('email.title')" :busy="sending" :dirty="dirty" :error="error || undefined" :error-code="code" @close="close">
    <form :id="formId" class="email-form" @submit.prevent="send">
      <template v-for="field in addresses" :key="field">
        <label :for="ids[field]">{{ t('email.' + field) }}</label>
        <input :id="ids[field]" :value="form[field]" @input="set(field, $event)" type="text" inputmode="email" autocomplete="off" dir="ltr"
          :aria-required="field === 'to' || undefined" :disabled="sending" :aria-describedby="`${formId}-hint`" />
      </template>
      <p :id="`${formId}-hint`" class="email-hint">{{ t('email.addressHint') }}</p>
      <label :for="ids.subject">{{ t('email.subject') }}</label>
      <input :id="ids.subject" :value="form.subject" @input="set('subject', $event)" type="text" :disabled="sending" dir="auto" />
      <label :for="ids.body">{{ t('email.body') }}</label>
      <textarea :id="ids.body" :value="form.body" @input="set('body', $event)" rows="8" :disabled="sending" dir="auto"></textarea>
    </form>
    <template #footer>
      <button type="button" :disabled="sending" @click="close">{{ t('action.cancel') }}</button>
      <button type="submit" :form="formId" :disabled="sending || !form.to.trim()">{{ t(sending ? 'email.sending' : 'email.send') }}</button>
    </template>
  </AppModal>
</template>
<style scoped>
.email-form { display: grid; gap: .25rem; }
.email-form label { margin-block-start: .5rem; font-weight: 600; }
.email-hint { margin: .25rem 0 0; font-size: .875rem; }
textarea { resize: vertical; }
</style>
