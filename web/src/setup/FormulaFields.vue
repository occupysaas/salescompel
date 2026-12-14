<script setup lang="ts">
// The formula fields of one object: a table, New formula field, and delete with a confirmation.
import { reactive, ref, watch, onBeforeUnmount } from 'vue';
import { t } from '../i18n';
import { FieldListState } from './field-state.ts';
import type { FormulaField } from './fields-api.ts';
import { onModalClosed } from '../app/route-modal.ts';
import AppModal from '../app/AppModal.vue';
import LoadingSpinner from '../app/LoadingSpinner.vue';
import RequestError from '../app/RequestError.vue';
const props = defineProps<{ object: string; state?: FieldListState }>();
const state = reactive(props.state ?? new FieldListState(t));
watch(() => props.object, object => { if (!props.state) void state.load(object); }, { immediate: true });
onModalClosed(() => { void state.load(state.object, true); });
onBeforeUnmount(() => state.cancel());
const base = () => `/setup/objects/${encodeURIComponent(props.object)}/formula-fields`;
const confirm = ref<InstanceType<typeof AppModal>>();
const pending = ref<FormulaField | null>(null);
function askDelete(field: FormulaField) { pending.value = field; state.deleteError = ''; confirm.value?.open(); }
function closeConfirm() { confirm.value?.close(); pending.value = null; }
async function confirmDelete() {
  if (pending.value && await state.remove(pending.value.fullName)) closeConfirm();
}
</script>
<template>
  <section :aria-busy="state.loading">
    <nav :aria-label="t('setup.breadcrumb')"><RouterLink to="/setup">{{ t('setup.title') }}</RouterLink> › <RouterLink to="/setup">{{ t('app.objects') }}</RouterLink> › <bdi>{{ state.label || object }}</bdi></nav>
    <div class="p-title">
      <h1 tabindex="-1">{{ t('setup.fieldsTitle') }}</h1>
      <RouterLink class="p-primary" :to="`${base()}/new`">{{ t('setup.newField') }}</RouterLink>
    </div>
    <p>{{ t('setup.fieldsHint') }}</p>
    <p v-if="state.error" class="p-error" role="alert"><RequestError :code="state.error" bare />
      <button type="button" @click="state.load(object)">{{ t('app.retry') }}</button>
    </p>
    <LoadingSpinner v-if="state.loading && !state.fields.length" />
    <div v-else-if="state.fields.length" class="p-table-wrap">
      <table>
        <caption>{{ t('setup.fieldsTitle') }}</caption>
        <thead><tr>
          <th scope="col">{{ t('setup.fieldLabel') }}</th><th scope="col">{{ t('setup.fieldName') }}</th>
          <th scope="col">{{ t('setup.returnType') }}</th><th scope="col">{{ t('setup.status') }}</th>
          <th scope="col">{{ t('setup.actions') }}</th>
        </tr></thead>
        <tbody><tr v-for="field in state.fields" :key="field.fullName">
          <td><RouterLink :to="`${base()}/${encodeURIComponent(field.name)}/edit`"><bdi>{{ field.label }}</bdi></RouterLink></td>
          <td><bdi dir="ltr">{{ field.name }}</bdi></td>
          <td>{{ t(`setup.type.${field.returnType}`) }}</td>
          <td :class="{ 'p-error': !field.calculated }"><bdi>{{ state.status(field) }}</bdi></td>
          <td><button type="button" :aria-label="t('setup.deleteNamed', { name: field.label })" @click="askDelete(field)">{{ t('setup.delete') }}</button></td>
        </tr></tbody>
      </table>
    </div>
    <p v-else-if="!state.loading && !state.error" role="status">{{ t('setup.noFields') }}</p>
    <LoadingSpinner v-if="state.loading && state.fields.length" inline />
    <AppModal ref="confirm" :title="t('setup.deleteFieldTitle')" :busy="state.deleting" :error="state.deleteError" initial-focus="[data-initial]" @close="closeConfirm">
      <p>{{ t('setup.deleteFieldConfirm', { name: pending?.label ?? '' }) }}</p>
      <template #footer>
        <button type="button" data-initial :disabled="state.deleting" @click="closeConfirm">{{ t('action.cancel') }}</button>
        <button type="button" class="p-danger" :disabled="state.deleting" @click="confirmDelete">{{ t('setup.delete') }}</button>
      </template>
    </AppModal>
  </section>
</template>
<style scoped>
th, td { text-align: start; }
</style>
