<script setup lang="ts">
import { ref, onBeforeUnmount } from 'vue';
import { t } from '../i18n';
import ModalShell from '../app/ModalShell.vue';
defineProps<{ title?: string; hint?: string }>();
const shell = ref<InstanceType<typeof ModalShell>>();
let resolve: ((leave: boolean) => void) | undefined;
function close(leave = false) {
  shell.value?.close();
  resolve?.(leave); resolve = undefined;
}
function ask(): Promise<boolean> {
  if (resolve) close();
  return new Promise(done => { resolve = done; shell.value?.open(); });
}
// A pending ask() must settle if the page goes away while the confirmation is open.
onBeforeUnmount(() => { resolve?.(false); resolve = undefined; });
defineExpose({ ask, close });
</script>
<template>
  <ModalShell ref="shell" :title="title || t('form.unsavedTitle')" initial-focus="[data-keep]" @close="close()">
    <p>{{ hint || t('form.unsavedHint') }}</p>
    <template #footer>
      <button type="button" data-keep @click="close()">{{ t('form.keepEditing') }}</button>
      <button type="button" class="p-danger" @click="close(true)">{{ t('form.discard') }}</button>
    </template>
  </ModalShell>
</template>
