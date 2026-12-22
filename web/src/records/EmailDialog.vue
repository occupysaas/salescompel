<script setup lang="ts">
import PersonIndicator from './PersonIndicator.vue';
import { computed, nextTick, reactive, ref, useId } from 'vue';
import { t, language, languages } from '../i18n';
import { sessionDateFormat } from '../session.ts';
import AppModal from '../app/AppModal.vue';
import EmailTemplatePicker from './EmailTemplatePicker.vue';
import EmailAttachments from './EmailAttachments.vue';
import { api, ApiError } from '../api.ts';
import { bounceWarning, clearBounce, type Bounce } from './bounce-state.ts';
import { errorKey, unknownCode } from '../error-messages.ts';
import { errorCode } from './errors.ts';
import LoadingSpinner from '../app/LoadingSpinner.vue';
import { contactRecipients, showContactPicker, emailDefaults, sendEmail, type EmailForm } from './email-state.ts';
import { TemplateState, templatesOffered } from './email-template-state.ts';
import { AttachmentsState, listRefusal } from './email-attachments-state.ts';
import { formatSize } from './notes-state.ts';

const props = defineProps<{ object: string; id: string; email?: string; personContactId?: string; bounce?: Bounce | null }>();
const emit = defineEmits<{ sent: []; 'bounce-cleared': [] }>();
const modal = ref<InstanceType<typeof AppModal>>();
const subjectInput = ref<HTMLInputElement>(), formElement = ref<HTMLFormElement>();
const formId = useId();
const addresses = ['to', 'cc', 'bcc'] as const;
const blank = (): EmailForm => ({ to: '', cc: '', bcc: '', subject: '', body: '' });
const form = ref<EmailForm>(blank()), start = ref<EmailForm>(blank());
const sending = ref(false), error = ref(''), code = ref<string>();
const templates = reactive(new TemplateState()), attachments = reactive(new AttachmentsState());
const offered = computed(() => templatesOffered(props.personContactId ? 'Contact' : props.object));
const dirty = computed(() => (['to', 'cc', 'bcc', 'subject', 'body'] as const).some(k => form.value[k] !== start.value[k])
  || form.value.recipientId !== start.value.recipientId || !!templates.chosenId || attachments.items.length > 0);
// A template is merged for the record, whose Email the server always adds (D79-06), so it is shown as fixed.
const recipientEmail = ref('');
const fixedRecipient = computed(() => templates.chosen && form.value.recipientId ? recipientEmail.value : '');
const ids = Object.fromEntries(['to', 'cc', 'bcc', 'subject', 'body'].map(f => [f, `${formId}-${f}`]));
// A bounced address among the recipients stops Send until it is taken out or confirmed (D80-12). A confirmation
// holds for this dialog's life, and `bounce-cleared` tells the record view to show the cleared fields.
// The warning and its focused button go, so focus moves to To and the dialog's own live region says why
// (the page's announcer sits outside the modal, which makes it inert).
const confirmed = ref(false), confirming = ref(false), confirmError = ref(''), announced = ref(false);
const warning = computed(() => confirmed.value ? null : bounceWarning(props.bounce ?? null, form.value, fixedRecipient.value));
function bouncedOn(value: string) {
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return value;
  const locale = languages.find(l => l.code === language.value)?.bcp47;
  return sessionDateFormat(locale, { dateStyle: 'medium', timeStyle: 'short' }).format(date);
}
async function confirmAddress() {
  if (confirming.value) return;
  confirming.value = true; confirmError.value = '';
  try {
    await api(`sobjects/${encodeURIComponent(props.object)}/${encodeURIComponent(props.id)}`, 'PATCH', props.bounce?.clear ?? clearBounce);
    confirmed.value = true;
    emit('bounce-cleared');
    await nextTick();
    formElement.value?.querySelector<HTMLElement>('[data-initial]')?.focus();
    announced.value = true;
  } catch (e) {
    confirmError.value = e instanceof ApiError && e.message && e.message !== e.code ? e.message : t(errorKey(errorCode(e)));
  } finally { confirming.value = false; }
}

const recipients = ref<Awaited<ReturnType<typeof contactRecipients>>>();
const contactSelect = ref<HTMLSelectElement>();
const loadingContacts = ref(false);
let generation = 0;
async function loadContacts() {
  const current = generation;
  loadingContacts.value = true;
  error.value = '';
  try {
    const options = await contactRecipients();
    if (current === generation) {
      recipients.value = options;
      await nextTick();
      contactSelect.value?.focus();
    }
  } catch (e) {
    if (current === generation) error.value = t(errorKey(errorCode(e)));
  } finally {
    if (current === generation) loadingContacts.value = false;
  }
}
function chooseContact(event: Event) {
  const id = (event.target as HTMLSelectElement).value;
  const contact = recipients.value?.find(r => r.Id === id);
  recipientEmail.value = contact?.Email ?? '';
  form.value.to = contact?.Email ?? '';
  form.value.recipientId = contact?.Id;
}
function open() {
  generation++;
  loadingContacts.value = false;
  recipients.value = undefined;
  form.value = { ...blank(), ...emailDefaults(props.object, { Id: props.id, Email: props.email, PersonContactId: props.personContactId }) };
  recipientEmail.value = props.email ?? '';
  start.value = { ...form.value };
  error.value = ''; code.value = undefined; confirmError.value = ''; announced.value = false;
  void templates.open(offered.value);
  void attachments.open(props.id);
  modal.value?.open();
}
function set(field: 'to' | 'cc' | 'bcc' | 'subject' | 'body', event: Event) {
  form.value[field] = (event.target as HTMLInputElement).value;
  if (field === 'to' && showContactPicker(props.object, props.personContactId)) form.value.recipientId = undefined;
}
function close() { if (!sending.value) modal.value?.close(); }
async function templateRemoved() { await nextTick(); subjectInput.value?.focus(); }
async function send() {
  if (sending.value || attachments.uploading || warning.value) return;
  const refused = listRefusal(attachments.items);
  if (refused) { error.value = t(refused.key, { count: refused.count ?? 0, limit: formatSize(refused.bytes ?? null) }); code.value = undefined; return; }
  sending.value = true; error.value = ''; code.value = undefined;
  try {
    // A chosen template replaces the typed subject and body, which stay in the form for "Remove template".
    await sendEmail({ ...form.value, templateId: templates.chosenId || undefined, attachmentIds: attachments.ids });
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
  <AppModal ref="modal" :title="t('email.title')" :busy="sending" :dirty="dirty" :error="error || undefined" :error-code="code" initial-focus="[data-initial]" @close="close">
    <form ref="formElement" :id="formId" class="email-form" @submit.prevent="send">
      <p class="p-sr-only" role="status" aria-atomic="true" data-announce>{{ announced ? t('email.bounce.confirmed') : '' }}</p>
      <div v-if="warning" class="email-bounce" role="alert" data-bounce>
        <p><strong>{{ t('email.bounce.title') }}</strong>{{ ' ' }}{{ t('email.bounce.text') }}</p>
        <dl>
          <dt>{{ t('email.bounce.address') }}</dt><dd><bdi dir="ltr">{{ warning.address }}</bdi></dd>
          <dt>{{ t('email.bounce.date') }}</dt><dd><bdi>{{ bouncedOn(warning.date) }}</bdi></dd>
          <template v-if="warning.reason"><dt>{{ t('email.bounce.reason') }}</dt><dd><bdi>{{ warning.reason }}</bdi></dd></template>
        </dl>
        <p v-if="warning.byTemplate">{{ t('email.bounce.byTemplate') }}</p>
        <p v-if="warning.canConfirm"><button type="button" :disabled="sending || confirming" @click="confirmAddress">{{ t('email.bounce.confirm') }}</button></p>
        <p v-else>{{ t('email.bounce.noAccess') }}</p>
        <p v-if="confirmError" class="p-error" role="alert"><bdi>{{ confirmError }}</bdi></p>
      </div>
      <template v-for="field in addresses" :key="field">
        <label :for="ids[field]">{{ t('email.' + field) }}</label>
        <input :id="ids[field]" :data-initial="field === 'to' ? '' : undefined" :value="form[field]" @input="set(field, $event)" type="text" inputmode="email" autocomplete="off" dir="ltr"
          :aria-required="field === 'to' || undefined" :disabled="sending" :aria-describedby="fixedRecipient ? `${formId}-hint ${formId}-fixed` : `${formId}-hint`" />
      </template>
      <div v-if="showContactPicker(object, personContactId)" :aria-busy="loadingContacts">
        <button v-if="!recipients" type="button" :disabled="sending || loadingContacts" @click="loadContacts">{{ t('email.chooseContact') }}</button>
        <LoadingSpinner v-if="loadingContacts" inline />
        <template v-if="recipients">
          <label :for="formId + '-contact'">{{ t('email.chooseContact') }}</label>
          <select ref="contactSelect" :id="formId + '-contact'" :value="form.recipientId ?? ''" :disabled="sending" @change="chooseContact">
            <option value="">{{ t('field.none') }}</option>
            <option v-for="r in recipients" :key="r.Id" :value="r.Id">{{ r.Name }}<PersonIndicator v-if="r.IsPersonAccount" text-only /> ({{ r.Email }})</option>
          </select>
        </template>
      </div>
      <p :id="`${formId}-hint`" class="email-hint">{{ t('email.addressHint') }}</p>
      <p v-if="fixedRecipient" :id="`${formId}-fixed`" class="email-hint email-fixed" dir="auto">{{ t('email.templateRecipient', { address: fixedRecipient }) }}</p>
      <EmailTemplatePicker v-if="offered" :state="templates" :disabled="sending" @removed="templateRemoved" />
      <template v-if="!templates.chosen">
        <label :for="ids.subject">{{ t('email.subject') }}</label>
        <input ref="subjectInput" :id="ids.subject" :value="form.subject" @input="set('subject', $event)" type="text" :disabled="sending" dir="auto" />
        <label :for="ids.body">{{ t('email.body') }}</label>
        <textarea :id="ids.body" :value="form.body" @input="set('body', $event)" rows="8" :disabled="sending" dir="auto"></textarea>
      </template>
      <EmailAttachments :state="attachments" :disabled="sending" />
    </form>
    <template #footer>
      <button type="button" :disabled="sending" @click="close">{{ t('action.cancel') }}</button>
      <button type="submit" :form="formId" :disabled="sending || !!attachments.uploading || !!warning || (!form.to.trim() && !fixedRecipient)">{{ t(sending ? 'email.sending' : 'email.send') }}</button>
    </template>
  </AppModal>
</template>
<style scoped>
.email-form { display: grid; gap: .25rem; }
.email-form label { margin-block-start: .5rem; font-weight: 600; }
.email-hint { margin: .25rem 0 0; font-size: .875rem; }
.email-fixed { font-weight: 600; }
.email-bounce { border: 2px solid currentColor; border-radius: .25rem; padding: .5rem .75rem; margin-block-end: .5rem; }
.email-bounce p, .email-bounce dl { margin: .25rem 0; }
.email-bounce dt { font-weight: 600; }
.email-bounce dd { margin: 0 0 .25rem; overflow-wrap: anywhere; }
textarea { resize: vertical; }
</style>
