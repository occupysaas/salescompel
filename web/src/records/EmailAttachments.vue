<script setup lang="ts">
import { useId } from 'vue';
import { t, i18n } from '../i18n';
import ErrorText from '../app/ErrorText.vue';
import { formatSize, type NoteItem } from './notes-state.ts';
import type { AttachmentsState } from './email-attachments-state.ts';

const props = defineProps<{ state: Pick<AttachmentsState, keyof AttachmentsState>; disabled?: boolean }>();
const id = useId();
const locale = () => String(i18n.global.locale.value).replace('_', '-');
const size = (bytes: number | null | undefined) => formatSize(bytes ?? null, locale());
function pick(file: NoteItem, event: Event) {
  const box = event.target as HTMLInputElement;
  // A refused file stays unchecked; the reason shows in the live region.
  box.checked = props.state.toggle(file, box.checked);
}
async function upload(event: Event) {
  const input = event.target as HTMLInputElement;
  const file = input.files?.[0];
  if (file) await props.state.upload(file);
  input.value = '';
}
</script>
<template>
  <fieldset v-if="state.files.length || state.filesError" class="email-files">
    <legend>{{ t('email.recordFiles') }}</legend>
    <p v-if="state.filesError" class="email-note">{{ t('email.filesError') }}</p>
    <label v-for="file in state.files" :key="file.key" class="email-check">
      <input type="checkbox" :checked="state.has(file.versionId ?? '')" :disabled="disabled || !!state.uploading" @change="pick(file, $event)" />
      <bdi>{{ file.title }}</bdi> <bdi dir="ltr">{{ size(file.size) }}</bdi>
    </label>
  </fieldset>
  <label :for="`${id}-upload`">{{ t('email.attachFile') }}</label>
  <input :id="`${id}-upload`" type="file" :disabled="disabled || !!state.uploading" @change="upload" />
  <template v-if="state.items.length">
    <p :id="`${id}-list`" class="email-heading">{{ t('email.attachments') }}</p>
    <ul class="email-list" :aria-labelledby="`${id}-list`">
      <li v-for="item in state.items" :key="item.id">
        <bdi>{{ item.title }}</bdi> <bdi dir="ltr">{{ size(item.size) }}</bdi>
        <button type="button" :disabled="disabled" :aria-label="t('email.removeAttachment', { title: item.title })" @click="state.remove(item.id)">{{ t('email.remove') }}</button>
      </li>
    </ul>
  </template>
  <p class="email-status" role="status" aria-live="polite" aria-atomic="true"><template v-if="state.uploading">{{ t('email.uploading', { name: state.uploading }) }}</template><ErrorText v-else-if="state.notice?.code" :code="state.notice.code" /><template v-else-if="state.notice">{{ t(state.notice.key, { count: state.notice.count ?? 0, limit: size(state.notice.bytes) }) }}</template></p>
</template>
<style scoped>
.email-files { display: grid; gap: .25rem; margin: .5rem 0 0; padding: .5rem; }
.email-files legend, .email-heading { font-weight: 600; }
.email-heading { margin: .5rem 0 0; }
.email-check { display: flex; gap: .5rem; align-items: center; font-weight: normal; }
.email-list { margin: 0; padding-inline-start: 1.25rem; }
.email-list li { display: flex; gap: .5rem; align-items: center; flex-wrap: wrap; }
.email-note, .email-status { margin: .25rem 0; font-size: .875rem; }
</style>
