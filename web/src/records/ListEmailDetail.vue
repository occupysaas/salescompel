<script setup lang="ts">
// One list email: a full-page modal over the list (docs/ui-ux.md) with its counts and a state per person
// (Plan 80, D80-20). Every server value is shown as text. It closes from its X, Escape or the footer's Close.
import { computed, onBeforeUnmount, ref, watch } from 'vue';
import { t, language, languages } from '../i18n';
import { useRouteModal } from '../app/route-modal.ts';
import { usePageUpdate } from '../app/page-update.ts';
import AppModal from '../app/AppModal.vue';
import { objects } from '../app/catalog.ts';
import LoadingSpinner from '../app/LoadingSpinner.vue';
import ErrorText from '../app/ErrorText.vue';
import { ApiError } from '../api.ts';
import { failureTime } from '../setup/flow-failures.ts';
import { errorCode } from './errors.ts';
import { listEmailApi, listStatusKey, reasonKey, statusKey, type ListEmailDetail } from './list-email-state.ts';

const props = defineProps<{ id: string }>();
const { close } = useRouteModal();
const listEmails = listEmailApi();
const detail = ref<ListEmailDetail | null>(null), loading = ref(false), error = ref(''), notFound = ref(false);
let version = 0;
onBeforeUnmount(() => { version++; });
const updatePage = usePageUpdate();
async function load() {
  const current = ++version;
  loading.value = true; error.value = ''; notFound.value = false;
  try {
    const found = await listEmails.get(props.id);
    if (current === version) detail.value = found;
  } catch (e) {
    if (current !== version) return;
    detail.value = null;
    if (e instanceof ApiError && e.status === 404) notFound.value = true;
    else error.value = errorCode(e);
  } finally { if (current === version) loading.value = false; }
  if (current === version) await updatePage();
}
watch(() => props.id, () => { detail.value = null; void load(); }, { immediate: true });
const locale = computed(() => languages.find(l => l.code === language.value)?.bcp47 ?? 'en-US');
const created = computed(() => detail.value ? failureTime(detail.value.createdDate, locale.value) || detail.value.createdDate : undefined);
const anyUnknown = computed(() => !!detail.value && (detail.value.unknown > 0 || detail.value.recipients.some(r => r.status === 'unknown')));
const listStatus = (status: string) => { const key = listStatusKey(status); return key ? t(key) : status; };
const record = (id: string) => `/r/${encodeURIComponent(detail.value?.object ?? '')}/${encodeURIComponent(id)}`;
</script>
<template>
  <AppModal size="full" :title="t(notFound ? 'app.notFound' : 'listEmail.detailTitle')" :title-detail="created" open-on-mount @close="close()">
    <section :aria-busy="loading">
      <template v-if="detail">
        <p><button type="button" :disabled="loading" @click="load()">{{ t('listEmail.refresh') }}</button>
          <LoadingSpinner v-if="loading" inline /></p>
        <dl class="list-email-facts">
          <dt>{{ t('listEmail.created') }}</dt><dd><bdi>{{ created }}</bdi></dd>
          <dt>{{ t('listEmail.object') }}</dt><dd><bdi>{{ objects.find(o => o.name === detail?.object)?.label ?? detail.object }}</bdi></dd>
          <dt>{{ t('listEmail.listStatusLabel') }}</dt><dd><bdi>{{ listStatus(detail.status) }}</bdi></dd>
          <dt>{{ t('listEmail.total') }}</dt><dd>{{ detail.total }}</dd>
          <dt>{{ t('listEmail.toSend') }}</dt><dd>{{ detail.pending + detail.queued }}</dd>
          <dt>{{ t('listEmail.status.sent') }}</dt><dd>{{ detail.sent }}</dd>
          <dt>{{ t('listEmail.status.skipped') }}</dt><dd>{{ detail.skipped }}</dd>
          <dt>{{ t('listEmail.status.failed') }}</dt><dd>{{ detail.failed }}</dd>
          <dt>{{ t('listEmail.status.unknown') }}</dt><dd>{{ detail.unknown }}</dd>
        </dl>
        <p v-if="anyUnknown" data-unknown-hint>{{ t('listEmail.unknownHint') }}</p>
        <div v-if="detail.recipients.length" class="p-table-wrap">
          <table>
            <caption>{{ t('listEmail.people') }}</caption>
            <thead><tr>
              <th scope="col">{{ t('listEmail.person') }}</th><th scope="col">{{ t('listEmail.personStatus') }}</th><th scope="col">{{ t('listEmail.reasonLabel') }}</th>
            </tr></thead>
            <tbody><tr v-for="person in detail.recipients" :key="person.id">
              <th scope="row"><RouterLink :to="record(person.id)"><bdi dir="ltr">{{ person.id }}</bdi></RouterLink></th>
              <td><template v-if="statusKey(person.status)">{{ t(statusKey(person.status)!) }}</template><bdi v-else data-raw>{{ person.status }}</bdi></td>
              <td><template v-if="reasonKey(person.reason)">{{ t(reasonKey(person.reason)!) }}</template><bdi v-else-if="person.reason" data-raw>{{ person.reason }}</bdi></td>
            </tr></tbody>
          </table>
        </div>
      </template>
      <p v-else-if="error" role="alert" class="p-error"><ErrorText :code="error" />
        <button type="button" @click="load()">{{ t('app.retry') }}</button></p>
      <template v-else-if="notFound"><p>{{ t('app.notFoundHint') }}</p><RouterLink to="/list-emails">{{ t('listEmail.historyTitle') }}</RouterLink></template>
      <LoadingSpinner v-else />
    </section>
    <template #footer><button type="button" @click="close()">{{ t('action.close') }}</button></template>
  </AppModal>
</template>
<style scoped>
.list-email-facts { display: grid; grid-template-columns: max-content 1fr; gap: .25rem 1rem; margin: 0 0 1rem; }
.list-email-facts dt { font-weight: 600; }
.list-email-facts dd { margin: 0; min-inline-size: 0; overflow-wrap: anywhere; }
th, td { text-align: start; }
th[scope="row"] { font-weight: normal; }
</style>
