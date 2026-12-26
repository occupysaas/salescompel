<script setup lang="ts">
// Sets, replaces or clears the secrets of one credential owner: a Legacy Password Named Credential's password or
// the authentication parameters of an External Credential's principal (docs/ui-ux.md, standard modal). Each input
// is write-only: it starts empty, is never filled from an answer, and is emptied after a save and on close. Only
// what was typed is sent, and Clear sends null. The values live in this modal only while it is open.
import { computed, reactive, ref, shallowRef, useId } from 'vue';
import { t } from '../i18n';
import AppModal from '../app/AppModal.vue';
import { SECRET_NAME, credentialFailure, sameName, secretRows, type SecretState, type SecretTarget, type SecretsInput } from './credentials-api.ts';
defineProps<{ title: string; titleDetail?: string }>();
const id = useId();
const modal = ref<InstanceType<typeof AppModal>>();
const target = shallowRef<SecretTarget | null>(null);
const states = ref<SecretState[]>([]);
const values = reactive<Record<string, string>>({});
const cleared = reactive<Record<string, boolean>>({});
const added = ref<string[]>([]);
const newName = ref(''), nameError = ref('');
const busy = ref(false), error = ref(''), saved = ref(false);
const rows = computed(() => {
  const out = secretRows(target.value?.names ?? null, states.value);
  for (const name of added.value) if (!out.some(r => sameName(r.name, name))) out.push({ name, set: false });
  return out;
});
const custom = computed(() => !!target.value && target.value.names === null);
const changed = computed(() => rows.value.some(r => !!values[r.name] || !!cleared[r.name]));
const text = (event: Event) => (event.target as HTMLInputElement).value;
const field = (i: number) => `${id}-secret-${i}`;
function wipe() {
  for (const key of Object.keys(values)) delete values[key];
  for (const key of Object.keys(cleared)) delete cleared[key];
  added.value = []; newName.value = ''; nameError.value = '';
}
function open(next: SecretTarget) {
  wipe();
  target.value = next; states.value = next.states;
  error.value = ''; saved.value = false;
  modal.value?.open();
}
function close() {
  wipe();
  target.value = null; states.value = []; saved.value = false; error.value = '';
  modal.value?.close();
}
function type(name: string, value: string) { values[name] = value; saved.value = false; }
function toggleClear(name: string, on: boolean) {
  cleared[name] = on; saved.value = false;
  if (on) delete values[name];
}
function addName() {
  const name = newName.value.trim();
  nameError.value = '';
  if (!SECRET_NAME.test(name)) { nameError.value = t('setup.credentials.secretNameInvalid'); return; }
  if (rows.value.some(r => sameName(r.name, name)) || target.value?.reserved.some(r => sameName(r, name))) {
    nameError.value = t('setup.credentials.secretNameTaken', { name }); return;
  }
  added.value = [...added.value, name]; newName.value = '';
}
async function save() {
  const current = target.value;
  if (!current || busy.value || !changed.value) return;
  const body: SecretsInput = {};
  for (const row of rows.value) {
    if (cleared[row.name]) body[row.name] = null;
    else if (values[row.name]) body[row.name] = values[row.name]!;
  }
  busy.value = true; error.value = ''; saved.value = false;
  try {
    const next = await current.save(body);
    if (target.value === current) { wipe(); states.value = next; saved.value = true; }
  } catch (e) {
    if (target.value === current) error.value = credentialFailure(e, t);
  } finally { busy.value = false; }
}
defineExpose({ open, close });
</script>
<template>
  <AppModal ref="modal" :title="title" :title-detail="titleDetail" :busy="busy" :dirty="changed" :error="error" @close="close">
    <form :id="`${id}-form`" autocomplete="off" @submit.prevent="save">
      <p class="hint">{{ t('setup.credentials.secretsHint') }}</p>
      <p v-if="!rows.length" role="status">{{ t(custom ? 'setup.credentials.noCustomSecrets' : 'setup.credentials.noSecrets') }}</p>
      <div v-for="(row, i) in rows" :key="row.name" class="secret" :data-secret="row.name">
        <label :for="field(i)"><bdi>{{ row.name }}</bdi></label>
        <input :id="field(i)" type="password" autocomplete="new-password" spellcheck="false" dir="ltr" :value="values[row.name] ?? ''"
          :disabled="busy || !!cleared[row.name]" :aria-describedby="`${field(i)}-state`" @input="type(row.name, text($event))" />
        <span :id="`${field(i)}-state`" data-state>{{ t(row.set ? 'setup.credentials.secretSet' : 'setup.credentials.secretNotSet') }}</span>
        <span v-if="row.set" class="clear">
          <input :id="`${field(i)}-clear`" type="checkbox" :checked="!!cleared[row.name]" :disabled="busy"
            @change="toggleClear(row.name, ($event.target as HTMLInputElement).checked)" />
          <label :for="`${field(i)}-clear`">{{ t('setup.credentials.clearSecret', { name: row.name }) }}</label>
        </span>
      </div>
      <div v-if="custom" class="add">
        <label :for="`${id}-new`">{{ t('setup.credentials.secretName') }}</label>
        <input :id="`${id}-new`" type="text" autocomplete="off" spellcheck="false" dir="ltr" maxlength="255" :value="newName" :disabled="busy"
          :aria-describedby="nameError ? `${id}-new-error` : undefined" @input="newName = text($event)" />
        <button type="button" :disabled="busy || !newName.trim()" @click="addName">{{ t('setup.credentials.addSecret') }}</button>
        <p v-if="nameError" :id="`${id}-new-error`" class="p-error" role="alert">{{ nameError }}</p>
      </div>
      <p role="status" data-saved>{{ saved ? t('setup.credentials.secretsSaved') : '' }}</p>
    </form>
    <template #footer>
      <button type="button" :disabled="busy" @click="close">{{ t('action.close') }}</button>
      <button type="submit" class="p-primary" :form="`${id}-form`" :disabled="busy || !changed">{{ t('action.save') }}</button>
    </template>
  </AppModal>
</template>
<style scoped>
.hint { color: var(--p-muted); font-size: .875rem; }
.secret, .add { display: flex; align-items: center; gap: .5rem; flex-wrap: wrap; margin-block-end: .75rem; }
.secret > label, .add > label { font-weight: 600; min-inline-size: 8rem; }
.clear label { margin-inline-start: .25rem; }
.add .p-error { flex-basis: 100%; margin: 0; }
</style>
