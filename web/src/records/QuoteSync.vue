<script setup lang="ts">
import { ref } from 'vue';
import { t } from '../i18n';
import { changeSync } from './quote-sync.ts';
import { errorCode } from './errors.ts';
const props = defineProps<{ opportunity: string; quote: string; syncing: boolean; loading: boolean }>();
const emit = defineEmits<{ saved: [] }>();
const busy = ref(false), error = ref('');
async function toggle() {
  if (busy.value || props.loading) return;
  busy.value = true; error.value = '';
  try {
    if (await changeSync(props.opportunity, props.quote, props.syncing, () => window.confirm(t('quote.confirmSync')))) emit('saved');
  } catch (e) { error.value = errorCode(e); }
  finally { busy.value = false; }
}
</script>
<template>
  <button type="button" :disabled="busy || loading" @click="toggle">{{ t(syncing ? 'quote.stopSync' : 'quote.startSync') }}</button>
  <p v-if="error" role="alert">{{ t('state.error') }} <bdi dir="ltr">{{ error }}</bdi></p>
</template>
