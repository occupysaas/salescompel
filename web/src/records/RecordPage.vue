<script setup lang="ts">
import { ref, reactive, watch, onBeforeUnmount } from 'vue';
import { usePageUpdate } from '../app/page-update.ts';
import { useRouter } from 'vue-router';
import { personAccountPath } from './person-account.ts';
import { RecordState } from './record-state.ts';
import { onModalClosed } from '../app/route-modal.ts';
import RecordView from './RecordView.vue';
import { describe } from './metadata.ts';
import AddToCampaign from './AddToCampaign.vue';
import QuoteSync from './QuoteSync.vue';
import { t } from '../i18n';
const router = useRouter();
const canQuote = ref(false);
const canAdd = ref(false);
const props = defineProps<{ object: string; id: string }>();
const state = reactive(new RecordState());
const updatePage = usePageUpdate();
watch(() => props.object, async (object, _, onCleanup) => {
  let current = true;
  onCleanup(() => { current = false; });
  canAdd.value = false; canQuote.value = false;
  if (object === 'Opportunity' || object === 'Quote') {
    const d = await describe(object === 'Opportunity' ? 'Quote' : 'Opportunity').catch(() => null);
    if (current) canQuote.value = object === 'Opportunity' ? !!d?.createable
      : !!d?.updateable && d.fields.some(f => f.name === 'SyncedQuoteId' && f.updateable);
    return;
  }
  if (object !== 'Lead' && object !== 'Contact' && object !== 'Account') return;
  const member = await describe('CampaignMember').catch(() => null);
  if (current) canAdd.value = !!member?.createable;
}, { immediate: true });
watch(() => [props.object, props.id], async () => {
  await state.open(props.object, props.id);
  const redirect = personAccountPath(props.object, state.record);
  if (redirect) await router.replace(redirect);
  else await updatePage();
}, { immediate: true });
// A form closed over this detail: reload it (its related lists remount with the new reloadKey).
// Skipped while the first load runs, as when a create replaces its form with this new record.
onModalClosed(() => { if (!state.loading) void state.refresh(); });
onBeforeUnmount(() => state.cancel());
</script>
<template><RecordView :state="state">
  <RouterLink v-if="canQuote && state.description && object === 'Opportunity'" :to="`/o/Quote/new?parent=OpportunityId:${id}`">{{ t('quote.new') }}</RouterLink>
  <QuoteSync v-if="canQuote && object === 'Quote' && typeof state.record.IsSyncing === 'boolean' && typeof state.record.OpportunityId === 'string'"
    :key="id" :opportunity="state.record.OpportunityId" :quote="id" :syncing="state.record.IsSyncing" :loading="state.loading" @saved="state.refresh()" />
  <AddToCampaign v-if="canAdd && object === 'Account' && typeof state.record.PersonContactId === 'string'"
    :key="id" object="Contact" :id="state.record.PersonContactId" @saved="state.refresh()" />
  <AddToCampaign v-else-if="canAdd && state.description && (object === 'Lead' || object === 'Contact')" :key="object + id" :object="object" :id="id" @saved="state.refresh()" />
</RecordView></template>
