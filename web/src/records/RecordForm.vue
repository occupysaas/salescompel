<script setup lang="ts">
import { computed, reactive, ref, watch, nextTick, onBeforeUnmount } from 'vue';
import { onBeforeRouteLeave, onBeforeRouteUpdate, useRouter, useRoute } from 'vue-router';
import { FormState } from './form-state.ts';
import { t, language, languages } from '../i18n';
import { onSessionEnded } from '../session.ts';
import { updatePage } from '../app/route-guard';
import RecordTypePicker from './RecordTypePicker.vue';
import FieldInput from './FieldInput.vue';
import LeaveDialog from './LeaveDialog.vue';
import NotFound from '../app/NotFound.vue';
const props = defineProps<{ object: string; id?: string }>();
const router = useRouter(), route = useRoute();
const state = reactive(new FormState());
const dialog = ref<InstanceType<typeof LeaveDialog>>();
const form = ref<HTMLFormElement>();
const topError = ref<HTMLElement>();
const locale = computed(() => languages.find(l => l.code === language.value)?.bcp47 ?? 'en-US');
let ended = false;
const stopSession = onSessionEnded(() => { ended = true; state.cancel(); dialog.value?.close(true); });
async function canLeave() { return ended || !state.dirty || await dialog.value?.ask() || false; }
onBeforeRouteLeave(canLeave);
onBeforeRouteUpdate(canLeave);
function beforeUnload(event: BeforeUnloadEvent) {
  if (!ended && state.dirty) { event.preventDefault(); event.returnValue = ''; }
}
window.addEventListener('beforeunload', beforeUnload);
onBeforeUnmount(() => { state.cancel(); stopSession(); window.removeEventListener('beforeunload', beforeUnload); });
async function load() {
  await state.open(props.object, props.id, typeof route.query.parent === 'string' ? route.query.parent : '');
  await nextTick(); updatePage();
}
watch(() => [props.object, props.id, route.query.parent], load, { immediate: true });
async function chooseType(id: string) {
  state.recordTypeId = id;
  await nextTick(); updatePage();
}
async function save() {
  const id = await state.save();
  if (id) { await router.push(`/r/${encodeURIComponent(state.object)}/${id}`); return; }
  await nextTick();
  const field = form.value?.querySelector<HTMLElement>('[aria-invalid="true"]');
  (field ?? topError.value)?.focus();
}
function cancel() {
  if (router.options.history.state.back) router.back();
  else void router.push(props.id ? `/r/${encodeURIComponent(props.object)}/${props.id}` : `/o/${encodeURIComponent(props.object)}`);
}
</script>
<template>
  <NotFound v-if="state.notFound" />
  <section v-else :aria-busy="state.loading || state.saving">
    <h1 tabindex="-1">{{ t(id ? 'editor.edit' : 'editor.new') }} <bdi>{{ state.description?.label ?? object }}</bdi></h1>
    <p v-if="state.loading" role="status">{{ t('state.loading') }}</p>
    <p v-if="state.error" ref="topError" class="p-error" role="alert" tabindex="-1"><template v-if="state.error === 'record.editDenied'">{{ t(state.error) }}</template>
      <template v-else-if="state.error === 'LIMIT_EXCEEDED'">{{ t('quote.limitExceeded') }}</template>
      <template v-else>{{ t('state.error') }} <bdi dir="ltr">{{ state.error }}</bdi></template>
      <button v-if="!state.description" :disabled="state.loading" @click="load">{{ t('app.retry') }}</button>
    </p>
    <p role="status" aria-atomic="true" class="p-sr-only">{{ state.errorCount ? t('a11y.formErrors', { count: state.errorCount }) : '' }}</p>
    <RecordTypePicker v-if="state.needsRecordType" :key="state.object" :options="state.recordTypeOptions" @choose="chooseType" @cancel="cancel" />
    <form v-else-if="state.description" ref="form" class="record-form" @submit.prevent="save">
      <fieldset :disabled="state.loading || state.saving">
        <p v-if="object === 'OpportunityLineItem'">{{ t('lineItem.priceHint') }}</p>
        <section v-for="(section, index) in state.sections" :key="index" class="p-panel">
          <h2 v-if="section.useHeading"><bdi>{{ section.heading }}</bdi></h2>
          <div v-for="(row, ri) in section.rows" :key="ri" class="layout-row" :style="{ gridTemplateColumns: `repeat(${section.columns}, minmax(0, 1fr))` }">
            <div v-for="(item, ii) in row" :key="ii">
              <template v-for="name in item.fields" :key="name">
                <FieldInput v-for="field in state.fields.filter(f => f.name === name)" :key="field.name"
                  :model-value="state.values[field.name] ?? ''" :field="field" @update:model-value="state.input(field.name, $event)" :label="field.label ?? item.label ?? field.name"
                  :disabled="state.loading || state.saving" :readonly="!state.writable(field)" :creating="!id"
                  :status-campaign="object === 'CampaignMember' && name === 'Status' ? String(state.values.CampaignId ?? state.record.CampaignId ?? '') : undefined"
                  :display="state.record[field.name]" :locale="locale" :currency="state.currency"
                  :lookup-options="state.lookupOptions[field.name] ?? []" :error="state.fieldErrors[field.name]" />
              </template>
            </div>
          </div>
        </section>
        <button class="p-primary" type="submit">{{ t('action.save') }}</button>
        <button type="button" @click="cancel">{{ t('action.cancel') }}</button>
      </fieldset>
    </form>
    <LeaveDialog ref="dialog" />
  </section>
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
