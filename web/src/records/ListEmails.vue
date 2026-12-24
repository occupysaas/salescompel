<script setup lang="ts">
// The user's newest 50 list emails (Plan 80, D80-16), without paging. A list opens in a full-page modal.
import { computed, ref } from 'vue';
import { t, language, languages } from '../i18n';
import { onModalClosed } from '../app/route-modal.ts';
import { objects } from '../app/catalog.ts';
import LoadingSpinner from '../app/LoadingSpinner.vue';
import ErrorText from '../app/ErrorText.vue';
import { failureTime } from '../setup/flow-failures.ts';
import { errorCode } from './errors.ts';
import { listEmailApi, listStatusKey, type ListEmailView } from './list-email-state.ts';

const listEmails = listEmailApi();
const items = ref<ListEmailView[]>([]), loading = ref(false), loaded = ref(false), error = ref('');
let version = 0;
async function load() {
  const current = ++version;
  loading.value = true; error.value = '';
  try {
    const found = await listEmails.list();
    if (current === version) { items.value = found; loaded.value = true; }
  } catch (e) { if (current === version) { items.value = []; loaded.value = false; error.value = errorCode(e); } }
  finally { if (current === version) loading.value = false; }
}
void load();
onModalClosed(() => { void load(); });
const locale = computed(() => languages.find(l => l.code === language.value)?.bcp47 ?? 'en-US');
const time = (value: string) => failureTime(value, locale.value) || value;
const statusText = (status: string) => { const key = listStatusKey(status); return key ? t(key) : status; };
</script>
<template>
  <section :aria-busy="loading">
    <h1 tabindex="-1">{{ t('listEmail.historyTitle') }}</h1>
    <p>{{ t('listEmail.historyHint') }}</p>
    <p v-if="error" class="p-error" role="alert"><ErrorText :code="error" />
      <button type="button" :disabled="loading" @click="load()">{{ t('app.retry') }}</button></p>
    <LoadingSpinner v-if="loading && !items.length" />
    <div v-else-if="items.length" class="p-table-wrap">
      <table>
        <caption>{{ t('listEmail.historyTitle') }}</caption>
        <thead><tr>
          <th scope="col">{{ t('listEmail.created') }}</th><th scope="col">{{ t('listEmail.object') }}</th>
          <th scope="col">{{ t('listEmail.listStatusLabel') }}</th><th scope="col">{{ t('listEmail.total') }}</th>
          <th scope="col">{{ t('listEmail.toSend') }}</th><th scope="col">{{ t('listEmail.status.sent') }}</th>
          <th scope="col">{{ t('listEmail.status.skipped') }}</th><th scope="col">{{ t('listEmail.status.failed') }}</th>
          <th scope="col">{{ t('listEmail.status.unknown') }}</th>
        </tr></thead>
        <tbody><tr v-for="item in items" :key="item.id">
          <th scope="row"><RouterLink :to="`/list-emails/${encodeURIComponent(item.id)}`"><bdi>{{ time(item.createdDate) }}</bdi></RouterLink></th>
          <td><bdi>{{ objects.find(o => o.name === item.object)?.label ?? item.object }}</bdi></td>
          <td><bdi>{{ statusText(item.status) }}</bdi></td>
          <td>{{ item.total }}</td><td>{{ item.pending + item.queued }}</td><td>{{ item.sent }}</td>
          <td>{{ item.skipped }}</td><td>{{ item.failed }}</td><td>{{ item.unknown }}</td>
        </tr></tbody>
      </table>
    </div>
    <p v-else-if="loaded && !error" role="status">{{ t('listEmail.none') }}</p>
    <LoadingSpinner v-if="loading && items.length" inline />
  </section>
</template>
<style scoped>
th, td { text-align: start; }
th[scope="row"] { font-weight: normal; }
</style>
