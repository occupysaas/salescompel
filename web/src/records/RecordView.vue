<script setup lang="ts">
import { computed, reactive, ref, nextTick, onBeforeUnmount } from 'vue';
import { useRouter } from 'vue-router';
import { t } from '../i18n';
import { announceAction } from '../app/announcements.ts';
import { ConvertState } from './convert-state.ts';
import { stageErrorLocation } from './path-state.ts';
import type { RecordState } from './record-state.ts';
import NotFound from '../app/NotFound.vue';
import LayoutSection from './LayoutSection.vue';
import SalesPath from './SalesPath.vue';
import RelatedList from './RelatedList.vue';
import DeleteDialog from './DeleteDialog.vue';
import ConvertLeadDialog from './ConvertLeadDialog.vue';
const props = defineProps<{ state: Pick<RecordState, keyof RecordState> }>();
const router = useRouter();
const path = ref<InstanceType<typeof SalesPath>>();
async function saveStage(stage: string) {
  if (!await props.state.saveStage(stage)) return;
  await nextTick();
  path.value?.restoreFocus(props.state.stageFocusTarget);
}
const dialog = ref<InstanceType<typeof DeleteDialog>>();
const title = computed(() => {
  const name = props.state.description?.fields.find(f => f.nameField);
  const raw = name ? props.state.record[name.name] : undefined;
  if (raw && typeof raw === 'object') return ['salutation', 'firstName', 'middleName', 'lastName', 'suffix'].map(k => (raw as Record<string, unknown>)[k]).filter(Boolean).join(' ');
  return String(raw ?? props.state.description?.label ?? props.state.object);
});
async function remove() {
  const object = props.state.object;
  const deleted = await props.state.remove();
  dialog.value?.close();
  if (deleted) await router.push(`/o/${encodeURIComponent(object)}`);
}
const heading = ref<HTMLElement>();
const convert = reactive(new ConvertState());
const convertDialog = ref<InstanceType<typeof ConvertLeadDialog>>();
onBeforeUnmount(() => convert.cancel());
function openConvert() {
  void convert.open({
    id: props.state.id, company: String(props.state.record.Company ?? ''), name: title.value,
    labels: props.state.description?.fields.find(f => f.name === 'Status')?.picklistValues,
  });
  convertDialog.value?.open();
}
async function convertLead() {
  const account = await convert.submit();
  if (!convert.converted) { await convertDialog.value?.focusError(); return; }
  // While the modal dialog is open, screen readers hear nothing from the page behind it.
  convertDialog.value?.close();
  if (!convert.error) await announceAction('a11y.converted');
  if (account) { await router.push(`/r/Account/${account}`); return; }
  // Somebody else converted the lead, or this user can't see its new account.
  await props.state.refresh();
  await nextTick();
  heading.value?.focus();
}
</script>
<template>
  <NotFound v-if="state.notFound" />
  <section v-else :aria-busy="state.loading">
    <div class="p-title"><h1 ref="heading" tabindex="-1"><bdi>{{ title }}</bdi></h1>
      <RouterLink v-if="state.description?.updateable && !state.converted" :to="`/r/${encodeURIComponent(state.object)}/${state.id}/edit`">{{ t('record.edit') }}</RouterLink>
      <button v-if="state.canConvert" :disabled="convert.saving" @click="openConvert">{{ t('convert.open') }}</button>
      <button v-if="state.description?.deletable" @click="dialog?.open()">{{ t('action.delete') }}</button>
    </div>
    <p v-if="state.loading" role="status">{{ t('state.loading') }}</p>
    <p v-if="state.error" class="p-error" role="alert"><template v-if="state.error === 'record.deleteDenied'">{{ t(state.error) }}</template>
      <template v-else>{{ t('state.error') }} <bdi dir="ltr">{{ state.error }}</bdi></template>
      <button :disabled="state.loading" @click="state.open(state.object, state.id)">{{ t('app.retry') }}</button>
    </p>
    <p v-if="stageErrorLocation(state.stageError, state.stageDialogOpen) === 'record'" class="p-error" role="alert">{{ state.stageError === 'record.editDenied' ? t(state.stageError) : state.stageError }}</p>
    <p v-if="convert.error && !convert.dialogOpen" class="p-error" role="alert"><template v-if="convert.error.startsWith('convert.')">{{ t(convert.error) }}</template>
      <template v-else>{{ t('state.error') }} <bdi dir="ltr">{{ convert.error }}</bdi></template>
    </p>
    <template v-if="state.description">
      <SalesPath ref="path" v-if="state.object === 'Opportunity'" :stages="state.stages" :current="String(state.record.StageName ?? '')" :can-edit="state.canEditStage" :busy="state.savingStage" :labels="state.description.fields.find(f => f.name === 'StageName')?.picklistValues" :error="state.stageError" @save="saveStage" @dialog-open="state.openStageDialog()" @dialog-close="state.stageDialogOpen = false" />
      <LayoutSection v-for="(section, i) in state.sections" :key="`${state.id}:${i}`" :section="section" :description="state.description" :record="state.record" :currency="state.currency" />
      <RelatedList v-for="rl in state.related" :key="`${state.reloadKey}:${rl.name}`" :object="state.object" :id="state.id" :related="rl" :currency="state.currency" />
      <section v-if="state.stored.length" class="p-panel" role="note"><h2>{{ t('record.storedHeading') }}</h2><p>{{ t('field.storedHint') }}</p>
        <ul><li v-for="field in state.stored" :key="field.name"><bdi>{{ field.label }} ({{ field.name }})</bdi> — <bdi>{{ field.type }}</bdi></li></ul>
      </section>
    </template>
    <DeleteDialog v-if="state.description?.deletable" ref="dialog" :busy="state.deleting" @confirm="remove" />
    <ConvertLeadDialog v-if="state.canConvert" ref="convertDialog" :state="convert" @confirm="convertLead" @close="convert.close()" />
  </section>
</template>
