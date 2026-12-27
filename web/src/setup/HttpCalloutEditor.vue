<script setup lang="ts">
// New and Edit HTTP Callout: a full-page modal with its own address (docs/ui-ux.md). The admin describes one request
// (method, path, query parameters, sample bodies) and Infer shows the types the server infers from the samples. The
// type of any value of a sample may be changed among String, Integer, Double and Boolean; the choice goes into
// overrides, keyed by the sample and the value's JSON pointer. Samples are not stored, so an edit asks for them again.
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
  CALLOUT_METHODS, CALLOUT_TYPES, calloutBody, calloutForm, calloutServiceBody, externalServicesApi, issueRows, overridePlaces, queryRow,
  serviceFailure, snapshot, takesBody, type CalloutForm, type ExternalServicesApi, type ServiceInference,
} from './external-services-api.ts';
const props = defineProps<{ name?: string; api?: ExternalServicesApi }>();
const api = props.api ?? externalServicesApi();
const id = useId();
const modal = ref<InstanceType<typeof AppModal>>();
const editing = computed(() => props.name ?? '');
const form = ref<CalloutForm>(calloutForm());
const initial = ref(snapshot(form.value));
const named = ref<string[]>([]);
const inferred = ref<ServiceInference | null>(null), inferredAs = ref('');
const loading = ref(false), loadError = ref(''), notFound = ref(false), busy = ref(false), error = ref(''), inferError = ref('');
let version = 0;
const dirty = computed(() => !loading.value && !notFound.value && snapshot(form.value) !== initial.value);
const fresh = computed(() => !!inferred.value && inferredAs.value === snapshot(form.value));
const places = computed(() => overridePlaces(form.value));
const withBody = computed(() => takesBody(form.value.method));
const namedChoices = computed(() => [...new Set([...named.value, ...(form.value.namedCredential ? [form.value.namedCredential] : [])])]);
const text = (event: Event) => (event.target as HTMLInputElement).value;
const checked = (event: Event) => (event.target as HTMLInputElement).checked;
const { close } = useRouteModal();
const { discard, closed } = useModalLeaveGuard({ requestClose: async () => await modal.value?.requestClose() ?? false, dirty: () => dirty.value, close });
async function load() {
  const v = ++version;
  form.value = calloutForm(); initial.value = snapshot(form.value); inferred.value = null;
  loading.value = true; loadError.value = ''; notFound.value = false; error.value = ''; inferError.value = '';
  void api.namedCredentials().then(list => { if (v === version) named.value = list; }, () => {});
  try {
    if (editing.value) {
      const d = await api.get(editing.value);
      if (v === version) { form.value = calloutForm(d); initial.value = snapshot(form.value); }
    }
  } catch (e) {
    if (v !== version) return;
    if (e instanceof ApiError && e.status === 404) notFound.value = true;
    else loadError.value = serviceFailure(e, t);
  } finally { if (v === version) loading.value = false; }
}
watch(() => props.name, () => { void load(); }, { immediate: true });
async function infer() {
  if (busy.value) return;
  busy.value = true; inferError.value = ''; error.value = '';
  const sent = snapshot(form.value);
  try { inferred.value = await api.infer(form.value.name.trim(), calloutBody(form.value)); inferredAs.value = sent; }
  catch (e) { inferred.value = null; inferError.value = serviceFailure(e, t); }
  finally { busy.value = false; }
}
async function save() {
  if (busy.value || loading.value || loadError.value || notFound.value) return;
  busy.value = true; error.value = '';
  let saved = false;
  try {
    const body = calloutServiceBody(form.value, !editing.value);
    if (editing.value) await api.update(editing.value, body);
    else await api.create(body);
    saved = true;
  } catch (e) { error.value = serviceFailure(e, t); }
  finally { busy.value = false; }
  if (saved) await discard();
}
function setOverride(place: string, type: string) { form.value.overrides = { ...form.value.overrides, [place]: type }; }
function removeQuery(i: number) { form.value.query.splice(i, 1); }
</script>
<template>
  <AppModal ref="modal" size="full" :title="t(notFound ? 'app.notFound' : editing ? 'setup.externalServices.editCallout' : 'setup.externalServices.newCallout')"
    :title-detail="notFound ? undefined : editing || undefined" :dirty="dirty" :busy="busy" :error="error" open-on-mount @close="closed">
    <section :aria-busy="loading">
      <p v-if="loadError" role="alert" class="p-error"><RequestError :code="loadError" bare />
        <button type="button" @click="load()">{{ t('app.retry') }}</button></p>
      <template v-else-if="notFound"><p>{{ t('app.notFoundHint') }}</p><RouterLink to="/">{{ t('app.home') }}</RouterLink></template>
      <LoadingSpinner v-else-if="loading" />
      <form v-else :id="`${id}-form`" class="svc-form" @submit.prevent="save">
        <p>{{ t('setup.externalServices.calloutHint') }}</p>
        <fieldset :disabled="busy">
          <label :for="`${id}-name`">{{ t('setup.externalServices.serviceName') }}</label>
          <input :id="`${id}-name`" :value="form.name" required maxlength="80" dir="ltr" autocomplete="off" :readonly="!!editing" @input="form.name = text($event)" />
          <label :for="`${id}-label`">{{ t('setup.externalServices.actionLabel') }}</label>
          <input :id="`${id}-label`" :value="form.label" required maxlength="80" autocomplete="off" @input="form.label = text($event)" />
          <label :for="`${id}-named`">{{ t('setup.externalServices.namedCredential') }}</label>
          <select :id="`${id}-named`" :value="form.namedCredential" required @change="form.namedCredential = text($event)">
            <option value="">{{ t('setup.externalServices.chooseNamed') }}</option>
            <option v-for="n in namedChoices" :key="n" :value="n">{{ n }}</option>
          </select>
          <label :for="`${id}-method`">{{ t('setup.externalServices.method') }}</label>
          <select :id="`${id}-method`" :value="form.method" @change="form.method = text($event)">
            <option v-for="m in CALLOUT_METHODS" :key="m" :value="m">{{ m }}</option>
          </select>
          <label :for="`${id}-path`">{{ t('setup.externalServices.path') }}</label>
          <input :id="`${id}-path`" :value="form.path" required dir="ltr" autocomplete="off" @input="form.path = text($event)" />
          <fieldset class="rows">
            <legend>{{ t('setup.externalServices.query') }}</legend>
            <p v-if="!form.query.length">{{ t('setup.externalServices.noQuery') }}</p>
            <div v-for="(q, i) in form.query" :key="q.key" class="row" data-query>
              <label :for="`${id}-q${q.key}-name`">{{ t('setup.externalServices.queryName') }}</label>
              <input :id="`${id}-q${q.key}-name`" :value="q.name" required dir="ltr" autocomplete="off" @input="q.name = text($event)" />
              <label :for="`${id}-q${q.key}-type`">{{ t('setup.externalServices.type') }}</label>
              <select :id="`${id}-q${q.key}-type`" :value="q.type" @change="q.type = text($event)">
                <option v-for="type in CALLOUT_TYPES" :key="type" :value="type">{{ type }}</option>
              </select>
              <input :id="`${id}-q${q.key}-required`" type="checkbox" :checked="q.required" @change="q.required = checked($event)" />
              <label :for="`${id}-q${q.key}-required`">{{ t('setup.externalServices.required') }}</label>
              <button type="button" :aria-label="t('setup.externalServices.removeQueryNamed', { name: q.name || String(i + 1) })" @click="removeQuery(i)">{{ t('setup.externalServices.remove') }}</button>
            </div>
            <button type="button" @click="form.query.push(queryRow())">{{ t('setup.externalServices.addQuery') }}</button>
          </fieldset>
          <p v-if="editing" class="hint">{{ t('setup.externalServices.samplesAgain') }}</p>
          <template v-if="withBody">
            <label :for="`${id}-request`">{{ t('setup.externalServices.requestSample') }}</label>
            <textarea :id="`${id}-request`" :value="form.requestSample" rows="8" dir="ltr" spellcheck="false" autocomplete="off" @input="form.requestSample = text($event)" />
          </template>
          <label :for="`${id}-response`">{{ t('setup.externalServices.responseSample') }}</label>
          <textarea :id="`${id}-response`" :value="form.responseSample" rows="8" dir="ltr" spellcheck="false" autocomplete="off" required @input="form.responseSample = text($event)" />
          <fieldset v-if="places.length" class="rows" data-overrides>
            <legend>{{ t('setup.externalServices.overrides') }}</legend>
            <p>{{ t('setup.externalServices.overridesHint') }}</p>
            <div v-for="(place, i) in places" :key="place" class="row">
              <label :for="`${id}-ov${i}`">{{ t('setup.externalServices.overrideOf', { place }) }}</label>
              <select :id="`${id}-ov${i}`" :value="form.overrides[place] ?? ''" :data-place="place" @change="setOverride(place, text($event))">
                <option value="">{{ t('setup.externalServices.asInferred') }}</option>
                <option v-for="type in CALLOUT_TYPES" :key="type" :value="type">{{ type }}</option>
              </select>
            </div>
          </fieldset>
          <p><button type="button" data-infer @click="infer">{{ t('setup.externalServices.infer') }}</button></p>
        </fieldset>
        <p v-if="inferError" role="alert" class="p-error"><RequestError :code="inferError" bare /></p>
        <template v-if="inferred && fresh">
          <ServiceIssues :title="t('setup.externalServices.errors')" :items="issueRows(inferred.errors)" kind="errors" alert />
          <section v-if="inferred.valid" data-preview>
            <h3>{{ t('setup.externalServices.preview') }}</h3>
            <div v-for="type in inferred.types" :key="type.name" class="p-table-wrap" :data-type="type.name">
              <table>
                <caption><bdi dir="ltr">{{ type.name }}</bdi></caption>
                <thead><tr><th scope="col">{{ t('setup.externalServices.name') }}</th><th scope="col">{{ t('setup.externalServices.type') }}</th></tr></thead>
                <tbody><tr v-for="f in type.fields" :key="f.flowName || f.name">
                  <th scope="row"><bdi dir="ltr">{{ f.name }}</bdi></th><td><bdi dir="ltr">{{ f.type }}</bdi></td>
                </tr></tbody>
              </table>
            </div>
          </section>
        </template>
      </form>
    </section>
    <template #footer>
      <button type="button" :disabled="busy" @click="discard">{{ t(notFound ? 'action.close' : 'action.cancel') }}</button>
      <button v-if="!notFound" type="submit" class="p-primary" :form="`${id}-form`" :disabled="busy || loading || !!loadError">{{ t('action.save') }}</button>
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
caption { text-align: start; font-weight: 600; }
</style>
