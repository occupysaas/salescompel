<script setup lang="ts">
// Who gets the emails about failed flows, and the modal that changes it: the last modifier or a list of addresses.
import { computed, ref, useId } from 'vue';
import { t } from '../i18n';
import { useModalLeaveGuard } from '../app/modal-leave-guard.ts';
import AppModal from '../app/AppModal.vue';
import LoadingSpinner from '../app/LoadingSpinner.vue';
import RequestError from '../app/RequestError.vue';
import { parseRecipients, type FlowFailuresState } from './flow-failures.ts';
const props = defineProps<{ state: FlowFailuresState }>();
const id = useId();
const modal = ref<InstanceType<typeof AppModal>>();
const opened = ref(false), toList = ref(false), addresses = ref('');
const stored = computed(() => props.state.recipients ?? []);
const dirty = computed(() => opened.value && (toList.value !== stored.value.length > 0 || addresses.value !== stored.value.join('\n')));
const ready = computed(() => !toList.value || parseRecipients(addresses.value).length > 0);
function open() {
  toList.value = stored.value.length > 0; addresses.value = stored.value.join('\n');
  props.state.saveError = ''; opened.value = true;
  modal.value?.open();
}
function close() { opened.value = false; modal.value?.close(); }
useModalLeaveGuard({ requestClose: async () => await modal.value?.requestClose() ?? true, dirty: () => dirty.value, close: async () => close() });
async function save() {
  if (ready.value && await props.state.saveRecipients(toList.value ? parseRecipients(addresses.value) : [])) close();
}
</script>
<template>
  <div :aria-busy="state.recipientsLoading">
    <LoadingSpinner v-if="state.recipientsLoading" inline />
    <p v-else-if="state.recipientsError" class="p-error" role="alert"><RequestError :code="state.recipientsError" bare />
      <button type="button" @click="state.loadRecipients()">{{ t('app.retry') }}</button></p>
    <p v-else-if="state.recipients">{{ t('setup.flowFailures.emailsTo') }}{{ ' ' }}<template v-if="!state.recipients.length">{{ t('setup.flowFailures.lastModifier') }}</template><template
      v-for="(address, i) in state.recipients" :key="address"><template v-if="i">{{ ', ' }}</template><bdi dir="ltr">{{ address }}</bdi></template>{{ ' ' }}
      <button type="button" @click="open">{{ t('setup.flowFailures.change') }}</button></p>
    <AppModal ref="modal" :title="t('setup.flowFailures.recipientsTitle')" :busy="state.saving" :dirty="dirty" :error="state.saveError" @close="close">
      <form :id="`${id}-form`" @submit.prevent="save">
        <fieldset :disabled="state.saving">
          <legend>{{ t('setup.flowFailures.recipientsWho') }}</legend>
          <div><input :id="`${id}-last`" type="radio" :name="`${id}-who`" :checked="!toList" @change="toList = false" /><label :for="`${id}-last`">{{ t('setup.flowFailures.toLastModifier') }}</label></div>
          <div><input :id="`${id}-list`" type="radio" :name="`${id}-who`" :checked="toList" @change="toList = true" /><label :for="`${id}-list`">{{ t('setup.flowFailures.toList') }}</label></div>
          <div v-if="toList" class="addresses">
            <label :for="`${id}-addresses`">{{ t('setup.flowFailures.addresses') }}</label>
            <textarea :id="`${id}-addresses`" :value="addresses" rows="6" dir="ltr" spellcheck="false" autocomplete="off" required :aria-describedby="`${id}-hint`" @input="addresses = ($event.target as HTMLTextAreaElement).value"></textarea>
            <p :id="`${id}-hint`" class="hint">{{ t('setup.flowFailures.addressesHint') }}</p>
          </div>
        </fieldset>
      </form>
      <template #footer>
        <button type="button" :disabled="state.saving" @click="close">{{ t('action.cancel') }}</button>
        <button type="submit" class="p-primary" :form="`${id}-form`" :disabled="state.saving || !ready">{{ t('action.save') }}</button>
      </template>
    </AppModal>
  </div>
</template>
<style scoped>
fieldset { border: 0; margin: 0; padding: 0; display: grid; gap: .5rem; }
legend { font-weight: 600; margin-block-end: .5rem; }
input[type="radio"] { margin-inline-end: .5rem; }
.addresses { display: grid; gap: .25rem; }
.addresses label { font-weight: 600; }
textarea { font: inherit; resize: vertical; }
.hint { margin: 0; color: var(--p-muted); font-size: .875rem; }
</style>
