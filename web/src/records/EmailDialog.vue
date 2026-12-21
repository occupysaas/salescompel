<script setup lang="ts">
import PersonIndicator from './PersonIndicator.vue';
import { computed, nextTick, reactive, ref, useId } from 'vue';
import { t } from '../i18n';
import AppModal from '../app/AppModal.vue';
import EmailTemplatePicker from './EmailTemplatePicker.vue';
import EmailAttachments from './EmailAttachments.vue';
import { ApiError } from '../api.ts';
import { errorKey, unknownCode } from '../error-messages.ts';
import { errorCode } from './errors.ts';
import LoadingSpinner from '../app/LoadingSpinner.vue';
import { contactRecipients, showContactPicker, emailDefaults, sendEmail, type EmailForm } from './email-state.ts';
import { TemplateState, templatesOffered } from './email-template-state.ts';
import { AttachmentsState, listRefusal } from './email-attachments-state.ts';
import { formatSize } from './notes-state.ts';

const props = defineProps<{ object: string; id: string; email?: string; personContactId?: string }>();
const emit = defineEmits<{ sent: [] }>();
const modal = ref<InstanceType<typeof AppModal>>();
const subjectInput = ref<HTMLInputElement>();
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
  error.value = ''; code.value = undefined;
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
  if (sending.value || attachments.uploading) return;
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
  <AppModal ref="modal" :title="t('email.title')" :busy="sending" :dirty="dirty" :error="error || undefined" :error-code="code" @close="close">
    <form :id="formId" class="email-form" @submit.prevent="send">
      <template v-for="field in addresses" :key="field">
        <label :for="ids[field]">{{ t('email.' + field) }}</label>
        <input :id="ids[field]" :value="form[field]" @input="set(field, $event)" type="text" inputmode="email" autocomplete="off" dir="ltr"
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
      <button type="submit" :form="formId" :disabled="sending || !!attachments.uploading || (!form.to.trim() && !fixedRecipient)">{{ t(sending ? 'email.sending' : 'email.send') }}</button>
    </template>
  </AppModal>
</template>
<style scoped>
.email-form { display: grid; gap: .25rem; }
.email-form label { margin-block-start: .5rem; font-weight: 600; }
.email-hint { margin: .25rem 0 0; font-size: .875rem; }
.email-fixed { font-weight: 600; }
textarea { resize: vertical; }
</style>
