<script setup lang="ts">
import { ref, watch } from 'vue';
import { useRouter } from 'vue-router';
import { t, language, languages } from '../i18n';
import { sessionDateFormat } from '../session.ts';
import { loadActivities, type ActivityAction, type ActivityRow } from './activity-state.ts';
import { errorCode } from './errors.ts';
import LoadingSpinner from '../app/LoadingSpinner.vue';
import ErrorText from '../app/ErrorText.vue';
import EmailDialog from './EmailDialog.vue';
import { loadEmailSettings, emailAllowed } from './email-state.ts';
import type { Bounce } from './bounce-state.ts';

const props = defineProps<{ object: string; id: string; email?: string; personContactId?: string; bounce?: Bounce | null }>();
// The email dialog cleared the record's bounce fields; the record view shows them cleared.
const emit = defineEmits<{ 'bounce-cleared': [] }>();
const router = useRouter();
const groups = ['open', 'history'] as const;
const actions = ['task', 'call', 'event'] as const;
const columns = ['subject', 'who', 'what', 'date', 'status', 'owner'] as const;
const lists = ref<{ open: ActivityRow[]; history: ActivityRow[] }>({ open: [], history: [] });
const error = ref(''), loading = ref(false), retry = ref(0);
const canEmail = ref(false), emailDialog = ref<InstanceType<typeof EmailDialog>>();
loadEmailSettings().then(s => { canEmail.value = emailAllowed(s); }, () => {});
const refreshing = ref(false);
let generation = 0;
// A refresh after a modal closes keeps the rows (focus and scroll hold); only its failure replaces them.
async function load(keep: boolean) {
  const current = ++generation;
  error.value = '';
  if (keep) refreshing.value = true; else { loading.value = true; lists.value = { open: [], history: [] }; }
  try {
    const data = await loadActivities(props.object, props.id);
    if (current === generation) lists.value = data;
  } catch (e) {
    if (current === generation) { lists.value = { open: [], history: [] }; error.value = errorCode(e); }
  } finally { if (current === generation) loading.value = refreshing.value = false; }
}
watch(() => [props.object, props.id, retry.value], () => load(false), { immediate: true });
function displayDate(value: string) {
  if (!value) return '';
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return value;
  const dateOnly = value.length === 10;
  const locale = languages.find(l => l.code === language.value)?.bcp47;
  return sessionDateFormat(locale, { dateStyle: 'medium', timeStyle: dateOnly ? undefined : 'short',
    ...(dateOnly ? { timeZone: 'UTC' } : {}) }).format(date);
}
function create(action: ActivityAction) {
  const field = ['Contact', 'Lead'].includes(props.object) ? 'WhoId' : 'WhatId';
  void router.push({ path: `/o/${action === 'event' ? 'Event' : 'Task'}/new`,
    query: { activity: action, parent: `${field}:${props.id}`, parentObject: props.object, who: props.personContactId } });
}
</script>
<template>
  <p v-if="error" role="alert" class="p-error"><ErrorText :code="error" />
    <button @click="retry++">{{ t('app.retry') }}</button></p>
  <section v-for="group in groups" :key="group" class="p-panel" :aria-busy="loading || refreshing">
    <div class="p-title"><h3>{{ t('activity.' + group) }}</h3>
      <div v-if="group === 'open'"><button v-for="action in actions" :key="action" @click="create(action)">{{ t('activity.' + action) }}</button>
        <button v-if="canEmail" type="button" @click="emailDialog?.open()">{{ t('activity.email') }}</button></div>
    </div>
    <LoadingSpinner v-if="loading" />
    <div v-else-if="lists[group].length" class="p-table-wrap"><table>
      <caption>{{ t('activity.' + group) }}</caption>
      <thead><tr><th v-for="col in columns" :key="col" scope="col">{{ t(col === 'owner' ? 'notes.owner' : 'activity.' + col) }}</th></tr></thead>
      <tbody><tr v-for="row in lists[group]" :key="row.id">
        <td><RouterLink :to="row.path"><bdi>{{ row.subject || row.id }}</bdi></RouterLink></td>
        <td><bdi>{{ row.who }}</bdi></td><td><bdi>{{ row.what }}</bdi></td><td><bdi>{{ displayDate(row.date) }}</bdi></td>
        <td><bdi>{{ row.status }}</bdi></td><td><bdi>{{ row.owner }}</bdi></td>
      </tr></tbody>
    </table></div>
    <p v-else-if="!error" role="status">{{ t('activity.empty') }}</p>
    <LoadingSpinner v-if="refreshing" inline />
  </section>
  <EmailDialog v-if="canEmail" ref="emailDialog" :object="object" :id="id" :email="email" :person-contact-id="personContactId" :bounce="bounce" @sent="load(true)" @bounce-cleared="emit('bounce-cleared')" />
</template>
