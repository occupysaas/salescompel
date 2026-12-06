<script setup lang="ts">
import { ref, useId, watch } from 'vue';
import { api } from '../api.ts';
import { t } from '../i18n';
import { addMember, statusOptions } from './campaign-member.ts';
import { errorCode } from './errors.ts';
import { announceAction } from '../app/announcements.ts';

const props = defineProps<{ object: 'Lead' | 'Contact'; id: string }>();
const emit = defineEmits<{ saved: [] }>();
const dialog = ref<HTMLDialogElement>();
const uid = useId();
const campaigns = ref<{ Id: string; Name: string }[]>([]);
const campaign = ref(''), status = ref(''), labels = ref<string[]>([]);
const lookupError = ref(''), error = ref(''), saving = ref(false);
async function open() {
  campaign.value = ''; status.value = ''; labels.value = [];
  lookupError.value = ''; error.value = '';
  dialog.value?.showModal();
  try {
    const q = 'SELECT Id,Name FROM Campaign ORDER BY Name LIMIT 200';
    campaigns.value = (await api<{records: typeof campaigns.value}>(`query?q=${encodeURIComponent(q)}`)).records;
  } catch (e) { lookupError.value = errorCode(e); }
}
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
    dialog.value?.close();
    emit('saved');
    await announceAction('a11y.saved');
  } catch (e) { error.value = e instanceof Error ? e.message : errorCode(e); }
  finally { saving.value = false; }
}
</script>
<template>
  <button @click="open">{{ t('campaign.add') }}</button>
  <dialog ref="dialog" :aria-labelledby="uid" @cancel="saving && $event.preventDefault()">
    <h2 :id="uid">{{ t('campaign.add') }}</h2>
    <form @submit.prevent="save">
      <fieldset :disabled="saving">
        <label>{{ t('campaign.campaign') }}
          <input v-model.trim="campaign" :list="uid + '-campaigns'" required :placeholder="t('field.lookupManual')" />
        </label>
        <datalist :id="uid + '-campaigns'"><option v-for="c in campaigns" :key="c.Id" :value="c.Id">{{ c.Name }}</option></datalist>
        <label>{{ t('campaign.status') }}
          <select v-model="status" required :disabled="!labels.length">
            <option value="">{{ t('field.none') }}</option>
            <option v-for="label in labels" :key="label">{{ label }}</option>
          </select>
        </label>
        <p v-if="error || lookupError" role="alert" class="p-error"><bdi>{{ error || lookupError }}</bdi></p>
        <button type="submit" :disabled="!status">{{ t('action.save') }}</button>
        <button type="button" @click="dialog?.close()">{{ t('action.cancel') }}</button>
      </fieldset>
    </form>
  </dialog>
</template>
<style scoped>
dialog { color: inherit; background: var(--p-bg, Canvas); max-inline-size: 30rem; }
dialog::backdrop { background: rgb(0 0 0 / .45); }
fieldset { border: 0; }
label { display: block; margin-block-end: 1rem; }
</style>
