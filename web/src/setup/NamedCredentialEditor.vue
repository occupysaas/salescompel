<script setup lang="ts">
// Create, show and edit one Named Credential: a full-page modal with its own address over Setup → Named Credentials
// (docs/ui-ux.md), so the password modal may open over it. Delete asks first. Saving a Legacy Password credential as
// another kind or protocol asks first too, because the server then clears its password; only that confirmation sends
// confirmProtocolChange. The password is set in CredentialSecretsModal and never shown.
import { computed, ref, useId, watch } from 'vue';
import { t } from '../i18n';
import { ApiError } from '../api.ts';
import { useRouteModal } from '../app/route-modal.ts';
import { useModalLeaveGuard } from '../app/modal-leave-guard.ts';
import AppModal from '../app/AppModal.vue';
import LoadingSpinner from '../app/LoadingSpinner.vue';
import RequestError from '../app/RequestError.vue';
import CredentialSecretsModal from './CredentialSecretsModal.vue';
import {
  CALLOUT_STATUSES, LEGACY_PROTOCOLS, NAMED_KINDS, PRINCIPAL_TYPES, credentialFailure, credentialsApi, headerRow, isLegacyPassword,
  namedForm, namedInput, passwordCleared, snapshot, valueLabel, type CredentialsApi, type NamedCredential, type NamedForm,
} from './credentials-api.ts';
const props = defineProps<{ name?: string; api?: CredentialsApi }>();
const api = props.api ?? credentialsApi();
const FLAGS = ['generateAuthorizationHeader', 'allowMergeFieldsInHeader', 'allowMergeFieldsInBody'] as const;
const id = useId();
const modal = ref<InstanceType<typeof AppModal>>(), confirmChange = ref<InstanceType<typeof AppModal>>();
const confirmDelete = ref<InstanceType<typeof AppModal>>(), secrets = ref<InstanceType<typeof CredentialSecretsModal>>();
const editing = computed(() => props.name ?? '');
const stored = ref<NamedCredential | null>(null);
const form = ref<NamedForm>(namedForm());
const initial = ref(snapshot(form.value));
const externals = ref<string[]>([]);
const loading = ref(false), loadError = ref(''), notFound = ref(false), busy = ref(false), error = ref(''), deleteError = ref('');
let version = 0;
const dirty = computed(() => !loading.value && !notFound.value && snapshot(form.value) !== initial.value);
const legacy = computed(() => form.value.kind === 'Legacy');
const hasPassword = computed(() => !!stored.value && isLegacyPassword(stored.value));
const passwordSet = computed(() => !!stored.value?.secrets.some(s => s.set));
// The stored choice stays selectable even when the list of External Credentials no longer holds it.
const externalChoices = computed(() => [...new Set([...externals.value, ...(form.value.externalCredential ? [form.value.externalCredential] : [])])]);
const text = (event: Event) => (event.target as HTMLInputElement).value;
const checked = (event: Event) => (event.target as HTMLInputElement).checked;
const { close, closeToPage } = useRouteModal();
const { discard, closed } = useModalLeaveGuard({ requestClose: async () => await modal.value?.requestClose() ?? false, dirty: () => dirty.value, close });
function reset(nc: NamedCredential | null) { stored.value = nc; form.value = namedForm(nc ?? undefined); initial.value = snapshot(form.value); }
async function load() {
  const v = ++version;
  reset(null);
  loading.value = true; loadError.value = ''; notFound.value = false; error.value = '';
  // The External Credentials only fill the choice; without them the stored choice still shows.
  void api.listExternal().then(list => { if (v === version) externals.value = list.map(e => e.name); }, () => {});
  try { if (editing.value) { const nc = await api.getNamed(editing.value); if (v === version) reset(nc); } }
  catch (e) {
    if (v !== version) return;
    if (e instanceof ApiError && e.status === 404) notFound.value = true;
    else loadError.value = credentialFailure(e, t);
  } finally { if (v === version) loading.value = false; }
}
watch(() => props.name, () => { void load(); }, { immediate: true });
async function save() {
  if (busy.value || loading.value || loadError.value || notFound.value) return;
  if (passwordCleared(stored.value, form.value)) { error.value = ''; confirmChange.value?.open(); return; }
  await write(false);
}
async function write(confirm: boolean) {
  busy.value = true; error.value = '';
  let saved = false;
  try {
    const body = { ...namedInput(form.value, !editing.value), ...(confirm ? { confirmProtocolChange: true } : {}) };
    if (editing.value) await api.updateNamed(editing.value, body);
    else await api.createNamed(body);
    saved = true;
  } catch (e) { error.value = credentialFailure(e, t); }
  finally { busy.value = false; }
  if (saved) await discard();
}
function closeChange() { confirmChange.value?.close(); }
async function confirmed() { closeChange(); await write(true); }
function askDelete() { deleteError.value = ''; confirmDelete.value?.open(); }
function closeDelete() { confirmDelete.value?.close(); }
async function remove() {
  busy.value = true; deleteError.value = '';
  let deleted = false;
  try { await api.deleteNamed(editing.value); deleted = true; }
  catch (e) { deleteError.value = credentialFailure(e, t); }
  finally { busy.value = false; }
  if (!deleted) return;
  closeDelete();
  // Nothing is left to keep; the row that opened the modal is gone, so focus goes to the page heading.
  initial.value = snapshot(form.value);
  await closeToPage({ focusPage: true });
}
function setPassword() {
  const name = editing.value;
  secrets.value?.open({
    names: ['Password'], states: stored.value?.secrets ?? [], reserved: [],
    save: async body => {
      const nc = await api.setNamedSecrets(name, body);
      if (stored.value && editing.value === name) stored.value = { ...stored.value, secrets: nc.secrets, revision: nc.revision };
      return nc.secrets;
    },
  });
}
function removeHeader(i: number) { form.value.headers.splice(i, 1); }
</script>
<template>
  <AppModal ref="modal" size="full" :title="t(notFound ? 'app.notFound' : editing ? 'setup.credentials.editNamed' : 'setup.credentials.newNamed')"
    :title-detail="notFound ? undefined : editing || undefined" :dirty="dirty" :busy="busy" :error="error" open-on-mount @close="closed">
    <section :aria-busy="loading">
      <p v-if="loadError" role="alert" class="p-error"><RequestError :code="loadError" bare />
        <button type="button" @click="load()">{{ t('app.retry') }}</button></p>
      <template v-else-if="notFound"><p>{{ t('app.notFoundHint') }}</p><RouterLink to="/">{{ t('app.home') }}</RouterLink></template>
      <LoadingSpinner v-else-if="loading" />
      <form v-else :id="`${id}-form`" class="cred-form" @submit.prevent="save">
        <fieldset :disabled="busy">
          <label :for="`${id}-name`">{{ t('setup.credentials.name') }}</label>
          <input :id="`${id}-name`" :value="form.name" required maxlength="80" dir="ltr" autocomplete="off" :readonly="!!editing" @input="form.name = text($event)" />
          <label :for="`${id}-label`">{{ t('setup.credentials.label') }}</label>
          <input :id="`${id}-label`" :value="form.label" required maxlength="80" autocomplete="off" @input="form.label = text($event)" />
          <label :for="`${id}-description`">{{ t('setup.credentials.description') }}</label>
          <input :id="`${id}-description`" :value="form.description" maxlength="255" autocomplete="off" @input="form.description = text($event)" />
          <label :for="`${id}-kind`">{{ t('setup.credentials.kindLabel') }}</label>
          <select :id="`${id}-kind`" :value="form.kind" @change="form.kind = text($event)">
            <option v-for="k in NAMED_KINDS" :key="k" :value="k">{{ valueLabel(t, 'kind', k) }}</option>
          </select>
          <label :for="`${id}-url`">{{ t('setup.credentials.url') }}</label>
          <input :id="`${id}-url`" :value="form.url" type="url" required dir="ltr" autocomplete="off" @input="form.url = text($event)" />
          <label :for="`${id}-status`">{{ t('setup.credentials.calloutStatus') }}</label>
          <select :id="`${id}-status`" :value="form.calloutStatus" @change="form.calloutStatus = text($event)">
            <option v-for="s in CALLOUT_STATUSES" :key="s" :value="s">{{ valueLabel(t, 'status', s) }}</option>
          </select>
          <template v-if="legacy">
            <label :for="`${id}-principal-type`">{{ t('setup.credentials.principalTypeLabel') }}</label>
            <select :id="`${id}-principal-type`" :value="form.principalType" @change="form.principalType = text($event)">
              <option v-for="p in PRINCIPAL_TYPES" :key="p" :value="p">{{ valueLabel(t, 'principalType', p) }}</option>
            </select>
            <label :for="`${id}-protocol`">{{ t('setup.credentials.protocolLabel') }}</label>
            <select :id="`${id}-protocol`" :value="form.protocol" @change="form.protocol = text($event)">
              <option v-for="p in LEGACY_PROTOCOLS" :key="p" :value="p">{{ valueLabel(t, 'protocol', p) }}</option>
            </select>
            <label :for="`${id}-username`">{{ t('setup.credentials.username') }}</label>
            <input :id="`${id}-username`" :value="form.username" dir="ltr" autocomplete="off" @input="form.username = text($event)" />
          </template>
          <template v-else>
            <label :for="`${id}-external`">{{ t('setup.credentials.externalCredential') }}</label>
            <select :id="`${id}-external`" :value="form.externalCredential" required @change="form.externalCredential = text($event)">
              <option value="">{{ t('setup.credentials.chooseExternal') }}</option>
              <option v-for="name in externalChoices" :key="name" :value="name">{{ name }}</option>
            </select>
          </template>
          <div v-for="flag in FLAGS" :key="flag" class="flag">
            <input :id="`${id}-${flag}`" type="checkbox" :checked="form[flag]" @change="form[flag] = checked($event)" />
            <label :for="`${id}-${flag}`">{{ t(`setup.credentials.${flag}`) }}</label>
          </div>
          <fieldset v-if="!legacy" class="rows">
            <legend>{{ t('setup.credentials.headers') }}</legend>
            <p v-if="!form.headers.length">{{ t('setup.credentials.noHeaders') }}</p>
            <div v-for="(h, i) in form.headers" :key="h.key" class="row" data-header>
              <label :for="`${id}-h${h.key}-name`">{{ t('setup.credentials.headerName') }}</label>
              <input :id="`${id}-h${h.key}-name`" :value="h.name" required dir="ltr" autocomplete="off" @input="h.name = text($event)" />
              <label :for="`${id}-h${h.key}-value`">{{ t('setup.credentials.headerValue') }}</label>
              <input :id="`${id}-h${h.key}-value`" :value="h.value" dir="ltr" autocomplete="off" @input="h.value = text($event)" />
              <label :for="`${id}-h${h.key}-seq`">{{ t('setup.credentials.sequence') }}</label>
              <input :id="`${id}-h${h.key}-seq`" :value="h.sequence" type="number" step="1" min="1" @input="h.sequence = text($event)" />
              <button type="button" :aria-label="t('setup.credentials.removeHeaderNamed', { name: h.name || String(i + 1) })" @click="removeHeader(i)">{{ t('setup.credentials.remove') }}</button>
            </div>
            <button type="button" @click="form.headers.push(headerRow())">{{ t('setup.credentials.addHeader') }}</button>
          </fieldset>
        </fieldset>
        <section v-if="hasPassword" class="password">
          <h3>{{ t('setup.credentials.password') }}</h3>
          <p data-password-state>{{ t(passwordSet ? 'setup.credentials.secretSet' : 'setup.credentials.secretNotSet') }}</p>
          <button type="button" :disabled="busy" @click="setPassword">{{ t('setup.credentials.setPassword') }}</button>
        </section>
      </form>
    </section>
    <template #footer>
      <button v-if="editing && !notFound" type="button" class="p-danger delete" :disabled="busy || loading || !!loadError" @click="askDelete">{{ t('setup.credentials.delete') }}</button>
      <button type="button" :disabled="busy" @click="discard">{{ t(notFound ? 'action.close' : 'action.cancel') }}</button>
      <button v-if="!notFound" type="submit" class="p-primary" :form="`${id}-form`" :disabled="busy || loading || !!loadError">{{ t('action.save') }}</button>
    </template>
  </AppModal>
  <AppModal ref="confirmChange" :title="t('setup.credentials.changeTitle')" :busy="busy" initial-focus="[data-initial]" @close="closeChange">
    <p>{{ t('setup.credentials.passwordWillClear', { name: editing }) }}</p>
    <template #footer>
      <button type="button" data-initial :disabled="busy" @click="closeChange">{{ t('form.keepEditing') }}</button>
      <button type="button" class="p-danger" :disabled="busy" @click="confirmed">{{ t('setup.credentials.saveAndClear') }}</button>
    </template>
  </AppModal>
  <AppModal ref="confirmDelete" :title="t('setup.credentials.deleteTitle')" :busy="busy" :error="deleteError" initial-focus="[data-initial]" @close="closeDelete">
    <p>{{ t('setup.credentials.deleteNamedConfirm', { name: editing }) }}</p>
    <template #footer>
      <button type="button" data-initial :disabled="busy" @click="closeDelete">{{ t('action.cancel') }}</button>
      <button type="button" class="p-danger" :disabled="busy" @click="remove">{{ t('setup.credentials.delete') }}</button>
    </template>
  </AppModal>
  <CredentialSecretsModal ref="secrets" :title="t('setup.credentials.passwordTitle')" :title-detail="editing" />
</template>
<style scoped>
.cred-form > fieldset { display: grid; gap: .35rem; border: 0; padding: 0; margin: 0; max-inline-size: 48rem; }
.cred-form label { font-weight: 600; }
.flag label, .row label { font-weight: normal; margin-inline: .35rem .75rem; }
.rows { border: 1px solid var(--p-hair, currentColor); padding: .5rem .75rem; margin-block: .5rem; }
.rows legend { font-weight: 600; }
.row { display: flex; align-items: center; flex-wrap: wrap; gap: .35rem; margin-block-end: .5rem; }
.password { margin-block: 1rem; }
.delete { margin-inline-end: auto; }
</style>
