<script setup lang="ts">
import { onBeforeUnmount, ref, useId, watch } from 'vue';
import { api, ApiError } from '../api.ts';
import { t } from '../i18n';
import { addMember, statusOptions } from './campaign-member.ts';
import { errorCode } from './errors.ts';
import { announceAction } from '../app/announcements.ts';

const props = defineProps<{ object: 'Lead' | 'Contact'; id: string }>();
const emit = defineEmits<{ saved: [] }>();
const dialog = ref<HTMLDialogElement>();
const campaignInput = ref<HTMLInputElement>();
let opener: HTMLElement | null = null;
const duplicateMessage = 'Already a campaign member.';
const uid = useId();
const campaigns = ref<{ Id: string; Name: string }[]>([]);
const campaign = ref(''), status = ref(''), labels = ref<string[]>([]);
const lookupError = ref(''), error = ref(''), saving = ref(false);
async function open() {
  campaign.value = ''; status.value = ''; labels.value = [];
  lookupError.value = ''; error.value = '';
  opener = document.activeElement as HTMLElement;
  dialog.value?.showModal();
  campaignInput.value?.focus();
  try {
    const q = 'SELECT Id,Name FROM Campaign ORDER BY Name LIMIT 200';
    campaigns.value = (await api<{records: typeof campaigns.value}>(`query?q=${encodeURIComponent(q)}`)).records;
  } catch (e) { lookupError.value = errorCode(e); }
}
function close() {
  if (saving.value) return;
  dialog.value?.close();
  opener?.focus();
}
function trap(event: KeyboardEvent) {
  if (event.key !== 'Tab') return;
  const controls = dialog.value?.querySelectorAll<HTMLElement>('input:enabled, select:enabled, button:enabled');
  const first = controls?.[0], last = controls?.[controls.length - 1];
  if (event.shiftKey && document.activeElement === first) { event.preventDefault(); last?.focus(); }
  else if (!event.shiftKey && document.activeElement === last) { event.preventDefault(); first?.focus(); }
}
onBeforeUnmount(() => dialog.value?.close());
watch(campaign, async (value, _, onCleanup) => {
  let current = true;
  onCleanup(() => { current = false; });
  status.value = ''; labels.value = []; error.value = '';
  try {
    const choices = await statusOptions(value);
    if (current) { labels.value = choices.labels; status.value = choices.selected; }
  } catch (e) { if (current) error.value = errorCode(e); }
}, { flush: 'sync' });
async function save() {
  if (!status.value || saving.value) return;
  saving.value = true; error.value = '';
  try {
    await addMember(campaign.value, props.object, props.id, status.value);
    saving.value = false;
    close();
    emit('saved');
    await announceAction('a11y.saved');
  } catch (e) { error.value = e instanceof ApiError && e.code === 'DUPLICATE_VALUE' && e.message === duplicateMessage ? duplicateMessage : errorCode(e); }
  finally { saving.value = false; }
}
</script>
<template>
  <button @click="open">{{ t('campaign.add') }}</button>
  <dialog ref="dialog" :aria-labelledby="uid" @cancel.prevent="close" @keydown="trap">
    <h2 :id="uid">{{ t('campaign.add') }}</h2>
    <form @submit.prevent="save">
      <fieldset :disabled="saving">
        <!-- Separate labels: a label wrapping a select adds the selected option to its accessible name. -->
        <label :for="uid + '-campaign'">{{ t('campaign.campaign') }}</label>
        <input :id="uid + '-campaign'" ref="campaignInput" v-model.trim="campaign" :list="uid + '-campaigns'" required :placeholder="t('field.lookupManual')" />
        <datalist :id="uid + '-campaigns'"><option v-for="c in campaigns" :key="c.Id" :value="c.Id">{{ c.Name }}</option></datalist>
        <label :for="uid + '-status'">{{ t('campaign.status') }}</label>
        <select :id="uid + '-status'" v-model="status" required :disabled="!labels.length">
          <option value="">{{ t('field.none') }}</option>
          <option v-for="label in labels" :key="label">{{ label }}</option>
        </select>
        <p v-if="error || lookupError" role="alert" class="p-error"><template v-if="error !== duplicateMessage">{{ t('state.error') }} </template><bdi>{{ (error || lookupError) === 'INSUFFICIENT_ACCESS_OR_READONLY' ? t('campaign.accessDenied') : error || lookupError }}</bdi></p>
        <button type="submit" :disabled="!status">{{ t('action.save') }}</button>
        <button type="button" @click="close">{{ t('action.cancel') }}</button>
      </fieldset>
    </form>
  </dialog>
</template>
<style scoped>
dialog { color: inherit; background: var(--p-bg, Canvas); max-inline-size: 30rem; }
dialog::backdrop { background: rgb(0 0 0 / .45); }
fieldset { border: 0; }
label { display: block; }
input, select { display: block; margin-block-end: 1rem; }
</style>
