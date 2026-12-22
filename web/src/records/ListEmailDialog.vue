<script setup lang="ts">
// Sends one template to the people chosen in a Contact or Lead list (Plan 80, D80-16). The requestId is made
// when the dialog opens and kept for a retry after an error, so a lost answer can't create a second list.
import { computed, nextTick, reactive, ref, useId } from 'vue';
import { t } from '../i18n';
import AppModal from '../app/AppModal.vue';
import EmailTemplatePicker from './EmailTemplatePicker.vue';
import { ApiError } from '../api.ts';
import { errorKey, unknownCode } from '../error-messages.ts';
import { errorCode } from './errors.ts';
import { TemplateState } from './email-template-state.ts';
import { listEmailApi, newRequestId, reasonKey, summary, type ListEmailDetail } from './list-email-state.ts';

const props = defineProps<{ object: string; ids: string[] }>();
const emit = defineEmits<{ sent: [detail: ListEmailDetail] }>();
const modal = ref<InstanceType<typeof AppModal>>();
// The result fills a live region that is always there, so it is announced; then focus goes to its first control,
// because the Send button that had it is replaced by Close.
const resultBox = ref<HTMLElement>(), closeButton = ref<HTMLButtonElement>();
const formId = useId();
const templates = reactive(new TemplateState());
const requestId = ref(''), sending = ref(false), error = ref(''), code = ref<string>();
const result = ref<ListEmailDetail | null>(null);
const outcome = computed(() => result.value ? summary(result.value) : null);
const dirty = computed(() => !result.value && !!templates.chosenId);
const listEmails = listEmailApi();
// A reason this app doesn't know is shown as its code; either is isolated from the sentence around it (U+2068, U+2069).
const reasonText = (reason: string) => { const key = reasonKey(reason); return `\u2068${key ? t(key) : reason}\u2069`; };

function open() {
  requestId.value = newRequestId();
  result.value = null; error.value = ''; code.value = undefined;
  void templates.open(true);
  modal.value?.open();
}
function close() { if (!sending.value) modal.value?.close(); }
async function send() {
  if (sending.value || result.value || !templates.chosenId || !props.ids.length) return;
  sending.value = true; error.value = ''; code.value = undefined;
  try {
    const detail = await listEmails.create({ requestId: requestId.value, object: props.object, templateId: templates.chosenId, recipientIds: [...props.ids] });
    result.value = detail;
    emit('sent', detail);
    sending.value = false;
    await nextTick();
    (resultBox.value?.querySelector<HTMLElement>('a') ?? closeButton.value)?.focus();
  } catch (e) {
    // The same requestId stays for the retry. The server's reason for a refusal is shown as it came.
    const c = errorCode(e);
    if (e instanceof ApiError && e.message && e.message !== e.code && !c.startsWith('REQUEST_LIMIT_EXCEEDED')) error.value = e.message;
    else { error.value = c.startsWith('REQUEST_LIMIT_EXCEEDED') ? c : t(errorKey(c)); code.value = unknownCode(c); }
  } finally { sending.value = false; }
}
defineExpose({ open });
</script>
<template>
  <AppModal ref="modal" :title="t('listEmail.title')" :busy="sending" :dirty="dirty" :error="error || undefined" :error-code="code" @close="close">
    <div ref="resultBox" role="status" data-result>
      <template v-if="result && outcome">
        <p>{{ t('listEmail.willSend', { count: outcome.toSend }) }}</p>
        <ul v-if="outcome.skipped.length">
          <li v-for="item in outcome.skipped" :key="item.reason" :data-reason="item.reason">{{ t('listEmail.skippedFor', { reason: reasonText(item.reason), count: item.count }) }}</li>
        </ul>
        <p><RouterLink :to="`/list-emails/${encodeURIComponent(result.id)}`" @click="close">{{ t('listEmail.viewList') }}</RouterLink></p>
      </template>
    </div>
    <form v-if="!result" :id="formId" class="list-email-form" @submit.prevent="send">
      <p>{{ t('listEmail.count', { count: ids.length }) }}</p>
      <EmailTemplatePicker :state="templates" :disabled="sending" />
      <p class="list-email-hint">{{ t('listEmail.oneEach') }}</p>
    </form>
    <template #footer>
      <button v-if="result" ref="closeButton" type="button" @click="close">{{ t('action.close') }}</button>
      <template v-else>
        <button type="button" :disabled="sending" @click="close">{{ t('action.cancel') }}</button>
        <button type="submit" :form="formId" data-send :disabled="sending || !templates.chosenId || !ids.length">{{ t(sending ? 'email.sending' : 'listEmail.sendNow') }}</button>
      </template>
    </template>
  </AppModal>
</template>
<style scoped>
.list-email-form { display: grid; gap: .25rem; }
.list-email-form label { margin-block-start: .5rem; font-weight: 600; }
.list-email-hint { margin: .25rem 0 0; font-size: .875rem; }
</style>
