<script setup lang="ts">
import { ref, onBeforeUnmount } from 'vue';
import { useRouter } from 'vue-router';
import { t } from '../i18n';
import type { DuplicateWarning } from '../api.ts';
import ModalShell from '../app/ModalShell.vue';
// Shown when a duplicate rule refuses a save (Plan 77). It lists the records
// the rule found and, when the rule only alerts, offers to save anyway.
const router = useRouter();
const shell = ref<InstanceType<typeof ModalShell>>();
const warning = ref<DuplicateWarning>();
let resolve: ((save: boolean) => void) | undefined;
function close(save = false) {
  shell.value?.close();
  resolve?.(save); resolve = undefined;
}
function ask(found: DuplicateWarning): Promise<boolean> {
  if (resolve) close();
  warning.value = found;
  return new Promise(done => { resolve = done; shell.value?.open(); });
}
// A pending ask() must settle if the page goes away while the dialog is open.
onBeforeUnmount(() => { resolve?.(false); resolve = undefined; });
defineExpose({ ask, close });
</script>
<template>
  <ModalShell ref="shell" :title="t('form.duplicatesTitle')" initial-focus="[data-back]" @close="close()">
    <p v-if="warning?.message"><bdi>{{ warning.message }}</bdi></p>
    <p>{{ t(warning?.allowSave ? 'form.duplicatesHint' : 'form.duplicatesBlocked') }}</p>
    <ul v-if="warning?.records.length" :aria-label="t('form.duplicatesList')">
      <li v-for="record in warning.records" :key="record.id">
        <a :href="router.resolve(`/r/${encodeURIComponent(record.object)}/${record.id}`).href" target="_blank" rel="noopener"><bdi>{{ record.name }}</bdi><span class="p-sr-only"> {{ t('form.opensNewTab') }}</span></a>
      </li>
    </ul>
    <template #footer>
      <button type="button" data-back @click="close()">{{ t('form.duplicatesBack') }}</button>
      <button v-if="warning?.allowSave" type="button" class="p-primary" @click="close(true)">{{ t('form.saveAnyway') }}</button>
    </template>
  </ModalShell>
</template>
