<script setup lang="ts">
import { personAccountPath } from './person-account.ts';
import { errorKey, knownError } from '../error-messages.ts';
import { computed, inject, reactive, ref, watch, nextTick, onBeforeUnmount, useId } from 'vue';
import { routerViewLocationKey, useRouter, useRoute } from 'vue-router';
import { FormState } from './form-state.ts';
import { t, language, languages } from '../i18n';
import { activityParents, newActivityDefaults } from './activity-state.ts';
import { sessionDateFormat, onSessionEnded } from '../session.ts';
import { usePageUpdate } from '../app/page-update.ts';
import { useRouteModal } from '../app/route-modal.ts';
import { useModalLeaveGuard } from '../app/modal-leave-guard.ts';
import { TABBABLE, tabStops } from '../app/focus-trap.ts';
import RecordTypePicker from './RecordTypePicker.vue';
import FieldInput from './FieldInput.vue';
import AssignCheckbox from './AssignCheckbox.vue';
import AppModal from '../app/AppModal.vue';
import DuplicateDialog from './DuplicateDialog.vue';
import LoadingSpinner from '../app/LoadingSpinner.vue';
const props = defineProps<{ object: string; id?: string }>();
const router = useRouter();
// This modal's own route (from its RouterView), so a closing form doesn't react to the route it closes to.
const view = inject(routerViewLocationKey, null), current = useRoute();
const parent = computed(() => { const p = (view?.value ?? current).query.parent; return typeof p === 'string' ? p : ''; });
const activity = computed(() => (view?.value ?? current).query.activity);
const parentObject = computed(() => (view?.value ?? current).query.parentObject);
const { close, overDetail } = useRouteModal();
const state = reactive(new FormState());
const updatePage = usePageUpdate();
const modal = ref<InstanceType<typeof AppModal>>();
const duplicates = ref<InstanceType<typeof DuplicateDialog>>();
const form = ref<HTMLFormElement>();
const formId = useId();
const locale = computed(() => languages.find(l => l.code === language.value)?.bcp47 ?? 'en-US');
const ended = ref(false);
const title = computed(() => state.notFound ? t('app.notFound') : t(props.id ? 'editor.edit' : 'editor.new'));
// The object label is isolated in the heading, like the error code in the alert.
const titleDetail = computed(() => state.notFound ? undefined : state.description?.label ?? props.object);
const special = computed(() => state.error === 'record.editDenied' || state.error === 'LIMIT_EXCEEDED');
const topError = computed(() => {
  if (!state.error) return '';
  if (state.error === 'record.editDenied') return t(state.error);
  if (state.error === 'LIMIT_EXCEEDED') return t('quote.limitExceeded');
  return t(errorKey(state.error));
});
const stopSession = onSessionEnded(() => { ended.value = true; state.cancel(); });
const { discard, closed } = useModalLeaveGuard({ requestClose: async () => await modal.value?.requestClose() ?? false, dirty: () => state.dirty, close, skip: () => ended.value });
onBeforeUnmount(() => { state.cancel(); stopSession(); });
function focusFirstField() {
  const fields = Array.from(form.value?.querySelectorAll<HTMLInputElement>(TABBABLE) ?? []);
  tabStops(fields)[0]?.focus();
}
async function load() {
  const kind = activity.value, object = parentObject.value;
  let defaults: Record<string, string> = {};
  if (!props.id && typeof object === 'string' && activityParents.includes(object)
      && ((props.object === 'Task' && (kind === 'task' || kind === 'call')) || (props.object === 'Event' && kind === 'event'))) {
    const match = /^(WhoId|WhatId):([A-Za-z0-9]{15}|[A-Za-z0-9]{18})$/.exec(parent.value);
    if (match) {
      const today = sessionDateFormat('sv-SE').format(new Date());
      defaults = newActivityDefaults(kind, object, match[2], today);
      const who = (view?.value ?? current).query.who;
      if (object === 'Account' && typeof who === 'string' && /^[a-zA-Z0-9]{15,18}$/.test(who)) defaults.WhoId = who;
    }
  }
  await state.open(props.object, props.id, parent.value, defaults);
  const redirect = personAccountPath(props.object, state.record);
  if (redirect) return router.replace(redirect);
  if (defaults.WhoId && object === 'Account') state.lookupTargets.WhoId = 'Contact';
  if (await updatePage()) focusFirstField();
}
watch(() => [props.object, props.id, parent.value, activity.value, parentObject.value], load, { immediate: true });
async function chooseType(id: string) {
  state.recordTypeId = id;
  if (await updatePage()) focusFirstField();
}
async function save() {
  let id = await state.save();
  // A duplicate rule refused the save: show what it found. An alert may be accepted, and a later
  // rule may then refuse the save again, so each refusal is shown.
  while (!id && state.duplicates && await duplicates.value?.ask(state.duplicates)) id = await state.save(true);
  if (id) {
    // Edits and creates over a detail return to it; a create over a page opens the new record.
    if (props.id || overDetail.value) await close();
    else await router.replace(`/r/${encodeURIComponent(state.object)}/${id}`);
    return;
  }
  await nextTick();
  const field = form.value?.querySelector<HTMLElement>('[aria-invalid="true"]');
  const alert = form.value?.closest('dialog')?.querySelector<HTMLElement>('p[role="alert"]');
  if (!field && alert) alert.tabIndex = -1;
  (field ?? alert)?.focus();
}
function cancel() { void discard(); }
</script>
<template>
  <AppModal ref="modal" size="standard" :title="title" :title-detail="titleDetail" :dirty="state.dirty && !ended" :busy="state.saving" :error="topError" :error-code="special || knownError(state.error) ? undefined : state.error || undefined" open-on-mount @close="closed">
    <template v-if="state.notFound"><p>{{ t('app.notFoundHint') }}</p><RouterLink to="/">{{ t('app.home') }}</RouterLink></template>
    <section v-else :aria-busy="state.loading || state.saving">
      <LoadingSpinner v-if="state.loading" />
      <p v-if="state.error && !state.description"><button :disabled="state.loading" @click="load">{{ t('app.retry') }}</button></p>
      <p role="status" aria-atomic="true" class="p-sr-only">{{ state.errorCount ? t('a11y.formErrors', { count: state.errorCount }) : '' }}</p>
      <RecordTypePicker v-if="state.needsRecordType" :key="state.object" :options="state.recordTypeOptions" @choose="chooseType" @cancel="cancel" />
      <form v-else-if="state.description" :id="formId" ref="form" class="record-form" @submit.prevent="save">
        <fieldset :disabled="state.loading || state.saving">
          <p v-if="object === 'OpportunityLineItem'">{{ t('lineItem.priceHint') }}</p>
          <section v-for="(section, index) in state.sections" :key="index" class="p-panel">
            <h3 v-if="state.person && index === 0">{{ t('record.personAccount') }}</h3>
            <h3 v-else-if="section.useHeading"><bdi>{{ section.heading }}</bdi></h3>
            <div v-for="(row, ri) in section.rows" :key="ri" class="layout-row" :style="{ gridTemplateColumns: `repeat(${section.columns}, minmax(0, 1fr))` }">
              <div v-for="(item, ii) in row" :key="ii">
                <template v-for="name in item.fields" :key="name">
                  <FieldInput v-for="field in state.fields.filter(f => f.name === name)" :key="field.name"
                    :model-value="state.values[field.name] ?? ''" :field="field" @update:model-value="state.input(field.name, $event)" :label="field.label ?? item.label ?? field.name"
                    :disabled="state.loading || state.saving" :readonly="!state.writable(field)" :creating="!id"
                    :status-campaign="object === 'CampaignMember' && name === 'Status' ? String(state.values.CampaignId ?? state.record.CampaignId ?? '') : undefined"
                    :initial-target="state.lookupTargets[field.name] ?? (parent.startsWith(field.name + ':') && typeof parentObject === 'string' ? parentObject : undefined)"
                    :display="state.record[field.name]" :locale="locale" :currency="String(state.values.CurrencyIsoCode || state.record.CurrencyIsoCode || state.currency)"
                    :lookup-options="state.lookupOptions[field.name] ?? []" :error="state.fieldErrors[field.name]" />
                </template>
              </div>
            </div>
          </section>
          <AssignCheckbox v-if="state.assignBox?.show" v-model="state.assign" :disabled="state.loading || state.saving" />
        </fieldset>
      </form>
    </section>
    <template v-if="!state.needsRecordType" #footer>
      <button type="button" :disabled="state.saving" @click="cancel">{{ t('action.cancel') }}</button>
      <button v-if="!state.notFound" class="p-primary" type="submit" :form="formId" :disabled="!state.description || state.loading || state.saving">{{ t('action.save') }}</button>
    </template>
  </AppModal>
  <DuplicateDialog ref="duplicates" />
</template>
<style scoped>
fieldset { border: 0; padding: 0; margin: 0; min-inline-size: 0; }
.layout-row { display: grid; gap: 1rem; }
.record-form :deep(label) { margin-block: 1rem; }
.record-form :deep(label[for]) { margin-block: 1rem 0; }
.record-form :deep(input), .record-form :deep(select), .record-form :deep(textarea) {
  display: block; inline-size: 100%; padding: .75rem; margin-block-start: .5rem;
  border: 1px solid var(--p-rule); background: var(--p-bg); color: var(--p-ink); font: inherit;
}
.record-form :deep(textarea) { min-block-size: 6rem; resize: vertical; }
.record-form :deep(input:focus-visible), .record-form :deep(select:focus-visible), .record-form :deep(textarea:focus-visible) { outline: 2px solid currentColor; outline-offset: 2px; }
.record-form :deep(.checkbox), .record-form :deep(.multi label) { display: flex; align-items: center; gap: .5rem; }
.record-form :deep(input[type=checkbox]) { inline-size: auto; margin: 0; }
.record-form :deep(output) { display: block; margin-block-start: .5rem; white-space: pre-line; overflow-wrap: anywhere; }
@media (max-width: 40rem) { .layout-row { grid-template-columns: minmax(0, 1fr) !important; } }
</style>
