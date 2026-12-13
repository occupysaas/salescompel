<script setup lang="ts">
import RequestError from '../app/RequestError.vue';
import { ref, useId, watch } from 'vue';
import { api, ApiError } from '../api.ts';
import { t } from '../i18n';
import { addMember, statusOptions } from './campaign-member.ts';
import { errorCode, limitMessage } from './errors.ts';
import { announceAction } from '../app/announcements.ts';
import AppModal from '../app/AppModal.vue';
import LoadingSpinner from '../app/LoadingSpinner.vue';

const props = defineProps<{ object: 'Lead' | 'Contact'; id: string }>();
const emit = defineEmits<{ saved: [] }>();
const modal = ref<InstanceType<typeof AppModal>>();
const duplicateMessage = 'Already a campaign member.';
const uid = useId();
const campaigns = ref<{ Id: string; Name: string }[]>([]);
const campaign = ref(''), status = ref(''), labels = ref<string[]>([]);
const lookupError = ref(''), error = ref(''), saving = ref(false);
// The campaign suggestions and a campaign's statuses load while the form stays usable.
const loadingCampaigns = ref(false), loadingStatuses = ref(false);
async function open() {
  campaign.value = ''; status.value = ''; labels.value = [];
  lookupError.value = ''; error.value = '';
  modal.value?.open();
  loadingCampaigns.value = true;
  try {
    const q = 'SELECT Id,Name FROM Campaign ORDER BY Name LIMIT 200';
    campaigns.value = (await api<{records: typeof campaigns.value}>(`query?q=${encodeURIComponent(q)}`)).records;
  } catch (e) { lookupError.value = errorCode(e); }
  finally { loadingCampaigns.value = false; }
}
function close() {
  if (saving.value) return;
  modal.value?.close();
}
watch(campaign, async (value, _, onCleanup) => {
  let current = true;
  onCleanup(() => { current = false; });
  status.value = ''; labels.value = []; error.value = ''; loadingStatuses.value = !!value;
  try {
    const choices = await statusOptions(value);
    if (current) { labels.value = choices.labels; status.value = choices.selected; }
  } catch (e) { if (current) error.value = errorCode(e); }
  finally { if (current) loadingStatuses.value = false; }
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
  <AppModal ref="modal" :title="t('campaign.add')" :busy="saving" initial-focus="[data-initial]" @close="close">
    <form :id="uid + '-form'" :aria-busy="loadingCampaigns || loadingStatuses" @submit.prevent="save">
      <fieldset :disabled="saving">
        <!-- Separate labels: a label wrapping a select adds the selected option to its accessible name. -->
        <label :for="uid + '-campaign'">{{ t('campaign.campaign') }}</label>
        <input :id="uid + '-campaign'" v-model.trim="campaign" data-initial :list="uid + '-campaigns'" required :placeholder="t('field.lookupManual')" />
        <LoadingSpinner v-if="loadingCampaigns" inline />
        <datalist :id="uid + '-campaigns'"><option v-for="c in campaigns" :key="c.Id" :value="c.Id">{{ c.Name }}</option></datalist>
        <label :for="uid + '-status'">{{ t('campaign.status') }}</label>
        <select :id="uid + '-status'" v-model="status" required :disabled="!labels.length">
          <option value="">{{ t('field.none') }}</option>
          <option v-for="label in labels" :key="label">{{ label }}</option>
        </select>
        <LoadingSpinner v-if="loadingStatuses" inline />
        <p v-if="error || lookupError" role="alert" class="p-error"><RequestError v-if="limitMessage(error || lookupError)" :code="error || lookupError" /><template v-else><template v-if="error !== duplicateMessage">{{ t('state.error') }} </template><bdi>{{ (error || lookupError) === 'INSUFFICIENT_ACCESS_OR_READONLY' ? t('campaign.accessDenied') : error || lookupError }}</bdi></template></p>
      </fieldset>
    </form>
    <template #footer>
      <button type="button" :disabled="saving" @click="close">{{ t('action.cancel') }}</button>
      <button type="submit" :form="uid + '-form'" :disabled="!status || saving">{{ t('action.save') }}</button>
    </template>
  </AppModal>
</template>
<style scoped>
fieldset { border: 0; padding: 0; margin: 0; }
label { display: block; }
input, select { display: block; margin-block-end: 1rem; }
</style>
