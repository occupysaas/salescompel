<script setup lang="ts">
// Create, show and edit one External Credential with its parameters and principals: a full-page modal with its own
// address over Setup → Named Credentials (docs/ui-ux.md), so a principal's secrets modal may open over it. Delete asks
// first and names the Named Credentials that use it; the server decides whether it refuses. Saving another protocol
// for a stored credential, or removing a stored principal that has secrets, asks first, because the server then clears
// those secrets; only that confirmation sends confirmProtocolChange.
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
  EXTERNAL_PROTOCOLS, PARAMETER_TYPES, credentialFailure, credentialsApi, externalForm, externalInput, fixedSecretNames, parameterRow,
  droppedWithSecrets, principalRow, sameName, secretsCleared, snapshot, valueLabel, type CredentialsApi, type ExternalCredential, type ExternalForm, type PrincipalRow,
} from './credentials-api.ts';
const props = defineProps<{ name?: string; api?: CredentialsApi }>();
const api = props.api ?? credentialsApi();
const id = useId();
const modal = ref<InstanceType<typeof AppModal>>(), confirmChange = ref<InstanceType<typeof AppModal>>();
const confirmDelete = ref<InstanceType<typeof AppModal>>(), secrets = ref<InstanceType<typeof CredentialSecretsModal>>();
const editing = computed(() => props.name ?? '');
const stored = ref<ExternalCredential | null>(null);
const form = ref<ExternalForm>(externalForm());
const initial = ref(snapshot(form.value));
const loading = ref(false), loadError = ref(''), notFound = ref(false), busy = ref(false), error = ref(''), deleteError = ref('');
const principal = ref('');
/** The principals whose secrets the save being confirmed clears; empty when the protocol changes (it clears every one). */
const dropping = ref<string[]>([]);
let version = 0;
const dirty = computed(() => !loading.value && !notFound.value && snapshot(form.value) !== initial.value);
const usedBy = computed(() => stored.value?.usedBy ?? []);
const text = (event: Event) => (event.target as HTMLInputElement).value;
/** The stored principal a row names; only a stored one has secrets. */
const storedPrincipal = (row: PrincipalRow) => stored.value?.principals.find(p => sameName(p.name, row.name));
const setCount = (row: PrincipalRow) => storedPrincipal(row)?.secrets.filter(s => s.set).length ?? 0;
const { close, closeToPage } = useRouteModal();
const { discard, closed } = useModalLeaveGuard({ requestClose: async () => await modal.value?.requestClose() ?? false, dirty: () => dirty.value, close });
function reset(ec: ExternalCredential | null) { stored.value = ec; form.value = externalForm(ec ?? undefined); initial.value = snapshot(form.value); }
async function load() {
  const v = ++version;
  reset(null);
  loading.value = true; loadError.value = ''; notFound.value = false; error.value = '';
  try { if (editing.value) { const ec = await api.getExternal(editing.value); if (v === version) reset(ec); } }
  catch (e) {
    if (v !== version) return;
    if (e instanceof ApiError && e.status === 404) notFound.value = true;
    else loadError.value = credentialFailure(e, t);
  } finally { if (v === version) loading.value = false; }
}
watch(() => props.name, () => { void load(); }, { immediate: true });
async function save() {
  if (busy.value || loading.value || loadError.value || notFound.value) return;
  const protocol = secretsCleared(stored.value, form.value), dropped = droppedWithSecrets(stored.value, form.value);
  if (protocol || dropped.length) { dropping.value = protocol ? [] : dropped; error.value = ''; confirmChange.value?.open(); return; }
  await write(false);
}
async function write(confirm: boolean) {
  busy.value = true; error.value = '';
  let saved = false;
  try {
    const body = { ...externalInput(form.value, !editing.value), ...(confirm ? { confirmProtocolChange: true } : {}) };
    if (editing.value) await api.updateExternal(editing.value, body);
    else await api.createExternal(body);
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
  try { await api.deleteExternal(editing.value); deleted = true; }
  catch (e) { deleteError.value = credentialFailure(e, t); }
  finally { busy.value = false; }
  if (!deleted) return;
  closeDelete();
  // Nothing is left to keep; the row that opened the modal is gone, so focus goes to the page heading.
  initial.value = snapshot(form.value);
  await closeToPage({ focusPage: true });
}
function editSecrets(row: PrincipalRow) {
  const found = storedPrincipal(row), ec = stored.value;
  if (!found || !ec) return;
  const name = ec.name;
  principal.value = found.name;
  secrets.value?.open({
    names: fixedSecretNames(ec.protocol), states: found.secrets,
    reserved: ec.parameters.filter(p => p.type === 'AuthParameter').map(p => p.name),
    save: async body => {
      const next = await api.setPrincipalSecrets(name, found.name, body);
      if (stored.value && editing.value === name) stored.value = { ...stored.value, principals: next.principals, revision: next.revision };
      return next.principals.find(p => sameName(p.name, found.name))?.secrets ?? [];
    },
  });
}
</script>
<template>
  <AppModal ref="modal" size="full" :title="t(notFound ? 'app.notFound' : editing ? 'setup.credentials.editExternal' : 'setup.credentials.newExternal')"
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
          <label :for="`${id}-protocol`">{{ t('setup.credentials.protocolLabel') }}</label>
          <select :id="`${id}-protocol`" :value="form.protocol" @change="form.protocol = text($event)">
            <option v-for="p in EXTERNAL_PROTOCOLS" :key="p" :value="p">{{ valueLabel(t, 'protocol', p) }}</option>
          </select>
          <fieldset class="rows">
            <legend>{{ t('setup.credentials.parameters') }}</legend>
            <p v-if="!form.parameters.length">{{ t('setup.credentials.noParameters') }}</p>
            <div v-for="(p, i) in form.parameters" :key="p.key" class="row" data-parameter>
              <label :for="`${id}-p${p.key}-type`">{{ t('setup.credentials.parameterType') }}</label>
              <select :id="`${id}-p${p.key}-type`" :value="p.type" dir="ltr" @change="p.type = text($event)">
                <option v-for="type in PARAMETER_TYPES" :key="type" :value="type">{{ type }}</option>
              </select>
              <label :for="`${id}-p${p.key}-name`">{{ t('setup.credentials.parameterName') }}</label>
              <input :id="`${id}-p${p.key}-name`" :value="p.name" required dir="ltr" autocomplete="off" @input="p.name = text($event)" />
              <label :for="`${id}-p${p.key}-value`">{{ t('setup.credentials.parameterValue') }}</label>
              <input :id="`${id}-p${p.key}-value`" :value="p.value" dir="ltr" autocomplete="off" @input="p.value = text($event)" />
              <label :for="`${id}-p${p.key}-seq`">{{ t('setup.credentials.sequence') }}</label>
              <input :id="`${id}-p${p.key}-seq`" :value="p.sequence" type="number" step="1" min="1" @input="p.sequence = text($event)" />
              <button type="button" :aria-label="t('setup.credentials.removeParameterNamed', { name: p.name || String(i + 1) })" @click="form.parameters.splice(i, 1)">{{ t('setup.credentials.remove') }}</button>
            </div>
            <button type="button" @click="form.parameters.push(parameterRow())">{{ t('setup.credentials.addParameter') }}</button>
          </fieldset>
          <fieldset class="rows">
            <legend>{{ t('setup.credentials.principals') }}</legend>
            <p v-if="!form.principals.length">{{ t('setup.credentials.noPrincipals') }}</p>
            <div v-for="(p, i) in form.principals" :key="p.key" class="row" data-principal>
              <label :for="`${id}-r${p.key}-name`">{{ t('setup.credentials.principalName') }}</label>
              <input :id="`${id}-r${p.key}-name`" :value="p.name" required dir="ltr" autocomplete="off" @input="p.name = text($event)" />
              <label :for="`${id}-r${p.key}-seq`">{{ t('setup.credentials.sequence') }}</label>
              <input :id="`${id}-r${p.key}-seq`" :value="p.sequence" type="number" step="1" min="1" @input="p.sequence = text($event)" />
              <label :for="`${id}-r${p.key}-ps`">{{ t('setup.credentials.permissionSet') }}</label>
              <input :id="`${id}-r${p.key}-ps`" :value="p.permissionSet" dir="ltr" autocomplete="off" @input="p.permissionSet = text($event)" />
              <template v-if="storedPrincipal(p)">
                <span data-secret-count>{{ t('setup.credentials.secretsSetCount', { count: setCount(p) }) }}</span>
                <button type="button" :aria-label="t('setup.credentials.editSecretsNamed', { name: p.name })" @click="editSecrets(p)">{{ t('setup.credentials.editSecrets') }}</button>
              </template>
              <button type="button" :aria-label="t('setup.credentials.removePrincipalNamed', { name: p.name || String(i + 1) })" @click="form.principals.splice(i, 1)">{{ t('setup.credentials.remove') }}</button>
            </div>
            <button type="button" @click="form.principals.push(principalRow())">{{ t('setup.credentials.addPrincipal') }}</button>
          </fieldset>
        </fieldset>
      </form>
    </section>
    <template #footer>
      <button v-if="editing && !notFound" type="button" class="p-danger delete" :disabled="busy || loading || !!loadError" @click="askDelete">{{ t('setup.credentials.delete') }}</button>
      <button type="button" :disabled="busy" @click="discard">{{ t(notFound ? 'action.close' : 'action.cancel') }}</button>
      <button v-if="!notFound" type="submit" class="p-primary" :form="`${id}-form`" :disabled="busy || loading || !!loadError">{{ t('action.save') }}</button>
    </template>
  </AppModal>
  <AppModal ref="confirmChange" :title="t('setup.credentials.changeTitle')" :busy="busy" initial-focus="[data-initial]" @close="closeChange">
    <p v-if="dropping.length">{{ t('setup.credentials.principalSecretsWillClear', { name: editing, principals: dropping.join(', ') }) }}</p>
    <p v-else>{{ t('setup.credentials.secretsWillClear', { name: editing }) }}</p>
    <template #footer>
      <button type="button" data-initial :disabled="busy" @click="closeChange">{{ t('form.keepEditing') }}</button>
      <button type="button" class="p-danger" :disabled="busy" @click="confirmed">{{ t('setup.credentials.saveAndClear') }}</button>
    </template>
  </AppModal>
  <AppModal ref="confirmDelete" :title="t('setup.credentials.deleteTitle')" :busy="busy" :error="deleteError" initial-focus="[data-initial]" @close="closeDelete">
    <p>{{ t('setup.credentials.deleteExternalConfirm', { name: editing }) }}</p>
    <template v-if="usedBy.length">
      <p>{{ t('setup.credentials.usedBy') }}</p>
      <ul data-used-by><li v-for="name in usedBy" :key="name"><bdi>{{ name }}</bdi></li></ul>
    </template>
    <template #footer>
      <button type="button" data-initial :disabled="busy" @click="closeDelete">{{ t('action.cancel') }}</button>
      <button type="button" class="p-danger" :disabled="busy" @click="remove">{{ t('setup.credentials.delete') }}</button>
    </template>
  </AppModal>
  <CredentialSecretsModal ref="secrets" :title="t('setup.credentials.secretsTitle')" :title-detail="principal" />
</template>
<style scoped>
.cred-form > fieldset { display: grid; gap: .35rem; border: 0; padding: 0; margin: 0; max-inline-size: 56rem; }
.cred-form label { font-weight: 600; }
.row label { font-weight: normal; margin-inline: .35rem .25rem; }
.rows { border: 1px solid var(--p-hair, currentColor); padding: .5rem .75rem; margin-block: .5rem; }
.rows legend { font-weight: 600; }
.row { display: flex; align-items: center; flex-wrap: wrap; gap: .35rem; margin-block-end: .5rem; }
.delete { margin-inline-end: auto; }
</style>
