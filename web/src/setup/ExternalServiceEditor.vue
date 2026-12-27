<script setup lang="ts">
// New and Edit External Service: a full-page modal with its own address (docs/ui-ux.md). The admin pastes a JSON or
// YAML document and validates it; the server lists each error and warning at its JSON pointer. When the document
// uses media types that need a mapping, a mapping step appears; its choice is sent as serviceBinding. A valid
// answer lists the operations to pick; Save sends the picked list. The stored document is never loaded here: on
// edit an empty text keeps it.
import { computed, ref, useId, watch } from 'vue';
import { t } from '../i18n';
import { ApiError } from '../api.ts';
import { useRouteModal } from '../app/route-modal.ts';
import { useModalLeaveGuard } from '../app/modal-leave-guard.ts';
import AppModal from '../app/AppModal.vue';
import LoadingSpinner from '../app/LoadingSpinner.vue';
import RequestError from '../app/RequestError.vue';
import ServiceIssues from './ServiceIssues.vue';
import {
  MEDIA_TARGETS, externalServicesApi, issueRows, serviceBody, serviceFailure, serviceForm, snapshot,
  type ExternalServicesApi, type ServiceDetail, type ServiceForm, type ServiceValidation,
} from './external-services-api.ts';
const props = defineProps<{ name?: string; api?: ExternalServicesApi }>();
const api = props.api ?? externalServicesApi();
const id = useId();
const modal = ref<InstanceType<typeof AppModal>>();
const editing = computed(() => props.name ?? '');
const stored = ref<ServiceDetail | null>(null);
const form = ref<ServiceForm>(serviceForm());
const initial = ref(snapshot(form.value));
const named = ref<string[]>([]);
// Every media type an answer asked to map, and those of the stored binding: the mapping step shows them.
const mediaTypes = ref<string[]>([]);
const result = ref<ServiceValidation | null>(null), validatedAs = ref('');
const picks = ref<{ name: string; active: boolean }[]>([]);
const loading = ref(false), loadError = ref(''), notFound = ref(false), busy = ref(false), error = ref(''), validateError = ref('');
let version = 0;
const dirty = computed(() => !loading.value && !notFound.value && snapshot(form.value) !== initial.value);
// The answer is about the form as it is now; any edit makes it stale.
const fresh = computed(() => !!result.value && validatedAs.value === snapshot(form.value));
const canSave = computed(() => fresh.value && !!result.value?.valid && !busy.value && !loading.value && !loadError.value && !notFound.value);
const namedChoices = computed(() => [...new Set([...named.value, ...(form.value.namedCredential ? [form.value.namedCredential] : [])])]);
const text = (event: Event) => (event.target as HTMLInputElement).value;
const checked = (event: Event) => (event.target as HTMLInputElement).checked;
const { close } = useRouteModal();
const { discard, closed } = useModalLeaveGuard({ requestClose: async () => await modal.value?.requestClose() ?? false, dirty: () => dirty.value, close });
function reset(d: ServiceDetail | null) {
  stored.value = d; form.value = serviceForm(d ?? undefined); initial.value = snapshot(form.value);
  mediaTypes.value = Object.keys(form.value.binding); result.value = null; picks.value = [];
}
async function load() {
  const v = ++version;
  reset(null);
  loading.value = true; loadError.value = ''; notFound.value = false; error.value = ''; validateError.value = '';
  // The Named Credentials only fill the choice; without them the stored choice still shows.
  void api.namedCredentials().then(list => { if (v === version) named.value = list; }, () => {});
  try { if (editing.value) { const d = await api.get(editing.value); if (v === version) reset(d); } }
  catch (e) {
    if (v !== version) return;
    if (e instanceof ApiError && e.status === 404) notFound.value = true;
    else loadError.value = serviceFailure(e, t);
  } finally { if (v === version) loading.value = false; }
}
watch(() => props.name, () => { void load(); }, { immediate: true });
const storedBinding = () => !!stored.value?.serviceBinding;
async function validate() {
  if (busy.value) return;
  busy.value = true; validateError.value = ''; error.value = '';
  const sent = snapshot(form.value);
  try {
    const res = await api.validate(serviceBody(form.value, { create: !editing.value, validate: true, storedBinding: storedBinding() }));
    const before = new Map(picks.value.map(p => [p.name, p.active]));
    picks.value = res.operations.map(o => ({ name: o.name, active: before.get(o.name) ?? (editing.value ? o.active : true) }));
    mediaTypes.value = [...new Set([...mediaTypes.value, ...res.mediaTypes])];
    result.value = res; validatedAs.value = sent;
  } catch (e) { result.value = null; validateError.value = serviceFailure(e, t); }
  finally { busy.value = false; }
}
async function save() {
  if (!canSave.value) return;
  busy.value = true; error.value = '';
  let saved = false;
  try {
    const body = serviceBody(form.value, { create: !editing.value, storedBinding: storedBinding(), operations: picks.value });
    if (editing.value) await api.update(editing.value, body);
    else await api.create(body);
    saved = true;
  } catch (e) { error.value = serviceFailure(e, t); }
  finally { busy.value = false; }
  if (saved) await discard();
}
function setBinding(type: string, target: string) { form.value.binding = { ...form.value.binding, [type]: target }; }
</script>
<template>
  <AppModal ref="modal" size="full" :title="t(notFound ? 'app.notFound' : editing ? 'setup.externalServices.editService' : 'setup.externalServices.newService')"
    :title-detail="notFound ? undefined : editing || undefined" :dirty="dirty" :busy="busy" :error="error" open-on-mount @close="closed">
    <section :aria-busy="loading">
      <p v-if="loadError" role="alert" class="p-error"><RequestError :code="loadError" bare />
        <button type="button" @click="load()">{{ t('app.retry') }}</button></p>
      <template v-else-if="notFound"><p>{{ t('app.notFoundHint') }}</p><RouterLink to="/">{{ t('app.home') }}</RouterLink></template>
      <LoadingSpinner v-else-if="loading" />
      <form v-else :id="`${id}-form`" class="svc-form" @submit.prevent="save">
        <fieldset :disabled="busy">
          <label :for="`${id}-name`">{{ t('setup.externalServices.name') }}</label>
          <input :id="`${id}-name`" :value="form.name" required maxlength="80" dir="ltr" autocomplete="off" :readonly="!!editing" @input="form.name = text($event)" />
          <label :for="`${id}-label`">{{ t('setup.externalServices.label') }}</label>
          <input :id="`${id}-label`" :value="form.label" required maxlength="80" autocomplete="off" @input="form.label = text($event)" />
          <label :for="`${id}-description`">{{ t('setup.externalServices.description') }}</label>
          <input :id="`${id}-description`" :value="form.description" maxlength="255" autocomplete="off" @input="form.description = text($event)" />
          <label :for="`${id}-named`">{{ t('setup.externalServices.namedCredential') }}</label>
          <select :id="`${id}-named`" :value="form.namedCredential" required @change="form.namedCredential = text($event)">
            <option value="">{{ t('setup.externalServices.chooseNamed') }}</option>
            <option v-for="n in namedChoices" :key="n" :value="n">{{ n }}</option>
          </select>
          <label :for="`${id}-schema`">{{ t('setup.externalServices.document') }}</label>
          <p v-if="editing" :id="`${id}-schema-hint`" class="hint">{{ t('setup.externalServices.documentKeep') }}</p>
          <textarea :id="`${id}-schema`" :value="form.schema" rows="14" dir="ltr" spellcheck="false" autocomplete="off" :required="!editing"
            :aria-describedby="editing ? `${id}-schema-hint` : undefined" @input="form.schema = text($event)" />
          <fieldset v-if="mediaTypes.length" class="rows" data-media-step>
            <legend>{{ t('setup.externalServices.mediaTypes') }}</legend>
            <p>{{ t('setup.externalServices.mediaTypesHint') }}</p>
            <div v-for="(type, i) in mediaTypes" :key="type" class="row">
              <label :for="`${id}-media${i}`">{{ t('setup.externalServices.mediaTypeOf', { type }) }}</label>
              <select :id="`${id}-media${i}`" :value="form.binding[type] ?? ''" @change="setBinding(type, text($event))">
                <option value="">{{ t('setup.externalServices.chooseMediaType') }}</option>
                <option v-for="m in MEDIA_TARGETS" :key="m" :value="m">{{ m }}</option>
              </select>
            </div>
          </fieldset>
          <p><button type="button" data-validate @click="validate">{{ t('setup.externalServices.validate') }}</button></p>
        </fieldset>
        <p v-if="validateError" role="alert" class="p-error"><RequestError :code="validateError" bare /></p>
        <template v-if="result && fresh">
          <p v-if="result.valid" role="status" data-valid>{{ t('setup.externalServices.valid') }}</p>
          <ServiceIssues :title="t('setup.externalServices.errors')" :items="issueRows(result.errors)" kind="errors" alert />
          <ServiceIssues :title="t('setup.externalServices.warnings')" :items="issueRows(result.warnings)" kind="warnings" />
          <ServiceIssues :title="t('setup.externalServices.notes')" :items="issueRows(result.notes)" kind="notes" />
          <fieldset v-if="result.valid && picks.length" class="rows" data-operation-picker :disabled="busy">
            <legend>{{ t('setup.externalServices.pickOperations') }}</legend>
            <div v-for="(p, i) in picks" :key="p.name" class="row">
              <input :id="`${id}-pick${i}`" type="checkbox" :checked="p.active" @change="p.active = checked($event)" />
              <label :for="`${id}-pick${i}`"><bdi dir="ltr">{{ p.name }}</bdi></label>
            </div>
          </fieldset>
        </template>
        <p v-if="!canSave && !busy && !loading" class="hint" data-validate-first>{{ t('setup.externalServices.validateFirst') }}</p>
      </form>
    </section>
    <template #footer>
      <button type="button" :disabled="busy" @click="discard">{{ t(notFound ? 'action.close' : 'action.cancel') }}</button>
      <button v-if="!notFound" type="submit" class="p-primary" :form="`${id}-form`" :disabled="!canSave">{{ t('action.save') }}</button>
    </template>
  </AppModal>
</template>
<style scoped>
.svc-form > fieldset { display: grid; gap: .35rem; border: 0; padding: 0; margin: 0; max-inline-size: 56rem; }
.svc-form label { font-weight: 600; }
.row label { font-weight: normal; margin-inline: .35rem .75rem; }
.rows { border: 1px solid var(--p-hair, currentColor); padding: .5rem .75rem; margin-block: .5rem; }
.rows legend { font-weight: 600; }
.row { display: flex; align-items: center; flex-wrap: wrap; gap: .35rem; margin-block-end: .5rem; }
.hint { margin: 0; color: var(--p-muted); font-size: .875rem; }
textarea { font-family: monospace; inline-size: 100%; }
</style>
