<script setup lang="ts">
import RequestError from '../app/RequestError.vue';
import { reactive, watch, onBeforeUnmount } from 'vue';
import { t, i18n } from '../i18n';
import AppModal from '../app/AppModal.vue';
import LoadingSpinner from '../app/LoadingSpinner.vue';
import { NotesState, formatSize, downloadUrl, type NoteItem } from './notes-state.ts';
const props = defineProps<{ id: string; state?: NotesState }>();
const state = props.state ?? reactive(new NotesState());
watch(() => props.id, id => { if (!props.state) void state.open(id); }, { immediate: true });
onBeforeUnmount(() => state.cancel());
const locale = () => String(i18n.global.locale.value).replace('_', '-');
const date = (v: string) => { const d = new Date(v); return v && !Number.isNaN(d.getTime()) ? new Intl.DateTimeFormat(locale(), { dateStyle: 'medium', timeStyle: 'short' }).format(d) : ''; };
// A link always has a name: an item without a title shows its id.
const name = (i: NoteItem) => i.title || i.key;
const typeLabel = (i: NoteItem) => (i.kind === 'note' || i.kind === 'classic') ? t('notes.note') : i.type || t('notes.attachment');
function act(item: NoteItem, event: Event) {
  event.preventDefault();
  if (item.kind === 'note') { (event.currentTarget as HTMLElement | null)?.focus(); void state.openNote(item); } else void state.download(item);
}
</script>
<template>
  <section class="p-panel">
    <div class="p-title"><h3>{{ t('notes.heading') }}</h3></div>
    <div :aria-busy="state.loading">
      <p v-if="state.error" class="p-error" role="alert"><RequestError :code="state.error" />
        <button :disabled="state.loading" @click="state.retry()">{{ t('app.retry') }}</button></p>
      <p v-if="state.downloadError" class="p-error" role="alert"><RequestError :code="state.downloadError" /></p>
      <LoadingSpinner v-if="state.loading" />
      <div v-else-if="state.items.length" class="p-table-wrap"><table>
        <caption>{{ t('notes.heading') }}</caption>
        <thead><tr><th scope="col">{{ t('notes.title') }}</th><th scope="col">{{ t('notes.type') }}</th><th scope="col">{{ t('notes.size') }}</th><th scope="col">{{ t('notes.owner') }}</th><th scope="col">{{ t('notes.modified') }}</th></tr></thead>
        <tbody><tr v-for="item in state.items" :key="item.kind + item.key">
          <!-- The anchor keeps the real href, but a new-tab open gets 401: the click handler fetches with the bearer token. -->
          <td><a v-if="item.kind === 'classic'" :href="'#' + item.path" :data-kind="item.kind"><bdi>{{ name(item) }}</bdi></a>
          <a v-else :href="downloadUrl(item)" :data-kind="item.kind" :aria-label="item.kind === 'note' ? undefined : t('notes.download', { name: name(item) })" @click="act(item, $event)"><bdi>{{ name(item) }}</bdi></a></td>
          <td><bdi>{{ typeLabel(item) }}</bdi></td>
          <td><bdi dir="ltr">{{ formatSize(item.size, locale()) }}</bdi></td>
          <td><bdi>{{ item.owner }}</bdi></td>
          <td>{{ date(item.modified) }}</td>
        </tr></tbody>
      </table></div>
      <p v-else-if="!state.loading && !state.error" role="status">{{ t('notes.empty') }}</p>
    </div>
    <AppModal v-if="state.note" open-on-mount :title="name(state.note)" @close="state.closeNote()">
      <div :aria-busy="state.noteLoading">
        <LoadingSpinner v-if="state.noteLoading" />
        <p v-else-if="state.noteError" class="p-error" role="alert">{{ t(state.noteError) }}</p>
        <pre v-else class="p-note-text" dir="auto">{{ state.noteText }}</pre>
      </div>
    </AppModal>
  </section>
</template>
