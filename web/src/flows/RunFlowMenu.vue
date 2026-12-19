<script setup lang="ts">
import { nextTick, onMounted, ref, useId } from 'vue';
import { t } from '../i18n';
import { onModalClosed } from '../app/route-modal.ts';
import LoadingSpinner from '../app/LoadingSpinner.vue';
import { screenFlowsApi, type MenuFlow } from './screen-flows-api.ts';

defineProps<{ recordId: string }>();
const listId = useId(), button = ref<HTMLButtonElement>();
const flows = ref<MenuFlow[]>([]), count = ref(0), loading = ref(true), expanded = ref(false);
let version = 0;
async function load() {
  const current = ++version;
  const hadFocus = !!button.value && button.value === document.activeElement;
  loading.value = true;
  expanded.value = false;
  try {
    const [menu, runs] = await Promise.all([screenFlowsApi.menu(), screenFlowsApi.paused()]);
    if (current === version) { flows.value = menu; count.value = runs.length; }
  } catch {
    if (current === version) { flows.value = []; count.value = 0; }
  } finally {
    if (current === version) {
      loading.value = false;
      if (hadFocus) {
        await nextTick();
        if (document.activeElement === document.body) button.value?.focus();
      }
    }
  }
}
onMounted(load);
onModalClosed(load);
function close() {
  expanded.value = false;
  button.value?.focus();
}
function escape(event: KeyboardEvent) {
  if (!expanded.value) return;
  event.preventDefault();
  event.stopPropagation();
  close();
}
function focusOut(event: FocusEvent) {
  if (!(event.currentTarget as HTMLElement).contains(event.relatedTarget as Node | null)) expanded.value = false;
}
</script>
<template>
  <span v-if="loading" aria-busy="true"><LoadingSpinner inline hide-text /></span>
  <div v-else-if="flows.length || count" class="flow-menu" @keydown.esc="escape" @focusout="focusOut">
    <button ref="button" type="button" :aria-expanded="expanded" :aria-controls="listId" @click="expanded = !expanded">{{ t('screenFlow.run') }}</button>
    <ul :id="listId" :hidden="!expanded">
      <li v-for="flow in flows" :key="flow.name"><RouterLink :to="`/flow/${encodeURIComponent(flow.name)}?recordId=${encodeURIComponent(recordId)}`" @click="close"><bdi>{{ flow.label }}</bdi></RouterLink></li>
      <li v-if="count"><RouterLink to="/paused-flows" @click="close">{{ t('screenFlow.pausedCount', { count }) }}</RouterLink></li>
    </ul>
  </div>
</template>
<style scoped>
.flow-menu { position: relative; }
ul { position: absolute; z-index: 1; inset-inline-end: 0; min-inline-size: 100%; inline-size: max-content; max-inline-size: min(22rem, 80vw); max-block-size: 60vh; overflow: auto;
  margin: .25rem 0 0; padding: .25rem; list-style: none; background: var(--p-bg, Canvas); border: 1px solid var(--p-hair, currentColor); border-radius: .25rem; }
a { display: block; padding: .35rem .6rem; overflow-wrap: anywhere; }
</style>
