<script setup lang="ts">
// Asks before deleting an External Service, from the list or from its detail. The safe choice has focus. A refusal
// (a flow uses the registration) shows in the dialog as an alert and the dialog stays open; a delete emits deleted.
import { ref } from 'vue';
import { t } from '../i18n';
import AppModal from '../app/AppModal.vue';
import { deleteFailure, type ExternalServicesApi } from './external-services-api.ts';
const props = defineProps<{ api: ExternalServicesApi }>();
const emit = defineEmits<{ deleted: [name: string] }>();
const modal = ref<InstanceType<typeof AppModal>>();
const name = ref(''), busy = ref(false), error = ref('');
function open(target: string) { name.value = target; error.value = ''; modal.value?.open(); }
function close() { if (!busy.value) modal.value?.close(); }
async function remove() {
  busy.value = true; error.value = '';
  let deleted = false;
  try { await props.api.remove(name.value); deleted = true; }
  catch (e) { error.value = deleteFailure(e, t, name.value); }
  finally { busy.value = false; }
  if (!deleted) return;
  modal.value?.close();
  emit('deleted', name.value);
}
defineExpose({ open });
</script>
<template>
  <AppModal ref="modal" :title="t('setup.externalServices.deleteTitle')" :title-detail="name" :busy="busy" :error="error" initial-focus="[data-initial]" @close="close">
    <p>{{ t('setup.externalServices.deleteConfirm', { name }) }}</p>
    <template #footer>
      <button type="button" data-initial :disabled="busy" @click="close">{{ t('action.cancel') }}</button>
      <button type="button" class="p-danger" :disabled="busy" @click="remove">{{ t('setup.externalServices.delete') }}</button>
    </template>
  </AppModal>
</template>
