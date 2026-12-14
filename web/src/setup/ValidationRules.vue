<script setup lang="ts">
// The validation rules of one object: a table, New rule, and delete with a confirmation.
import { reactive, ref, watch, onBeforeUnmount } from 'vue';
import { t, language, languages } from '../i18n';
import { RuleListState } from './rule-state.ts';
import type { Rule } from './rules-api.ts';
import { onModalClosed } from '../app/route-modal.ts';
import AppModal from '../app/AppModal.vue';
import LoadingSpinner from '../app/LoadingSpinner.vue';
import RequestError from '../app/RequestError.vue';
const props = defineProps<{ object: string; state?: RuleListState }>();
const state = reactive(props.state ?? new RuleListState(t));
watch(() => props.object, object => { if (!props.state) void state.load(object); }, { immediate: true });
onModalClosed(() => { void state.load(state.object, true); });
onBeforeUnmount(() => state.cancel());
const base = () => `/setup/objects/${encodeURIComponent(props.object)}/validation-rules`;
const locale = () => languages.find(l => l.code === language.value)?.bcp47 ?? 'en-US';
function modified(value: string): string {
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? '' : new Intl.DateTimeFormat(locale(), { dateStyle: 'medium' }).format(date);
}
const confirm = ref<InstanceType<typeof AppModal>>();
const pending = ref<Rule | null>(null);
function askDelete(rule: Rule) { pending.value = rule; state.deleteError = ''; confirm.value?.open(); }
function closeConfirm() { confirm.value?.close(); pending.value = null; }
async function confirmDelete() {
  if (pending.value && await state.remove(pending.value.fullName)) closeConfirm();
}
</script>
<template>
  <section :aria-busy="state.loading">
    <nav :aria-label="t('setup.breadcrumb')"><RouterLink to="/setup">{{ t('setup.title') }}</RouterLink> › <RouterLink to="/setup">{{ t('app.objects') }}</RouterLink> › <bdi>{{ state.label || object }}</bdi></nav>
    <div class="p-title">
      <h1 tabindex="-1">{{ t('setup.rulesTitle') }}</h1>
      <RouterLink class="p-primary" :to="`${base()}/new`">{{ t('setup.newRule') }}</RouterLink>
    </div>
    <p>{{ t('setup.rulesHint') }}</p>
    <p v-if="state.error" class="p-error" role="alert"><RequestError :code="state.error" bare />
      <button type="button" @click="state.load(object)">{{ t('app.retry') }}</button>
    </p>
    <LoadingSpinner v-if="state.loading && !state.rules.length" />
    <div v-else-if="state.rules.length" class="p-table-wrap">
      <table>
        <caption>{{ t('setup.rulesTitle') }}</caption>
        <thead><tr>
          <th scope="col">{{ t('setup.name') }}</th><th scope="col">{{ t('setup.active') }}</th>
          <th scope="col">{{ t('setup.errorLocation') }}</th><th scope="col">{{ t('setup.modified') }}</th>
          <th scope="col">{{ t('setup.actions') }}</th>
        </tr></thead>
        <tbody><tr v-for="rule in state.rules" :key="rule.fullName">
          <td><RouterLink :to="`${base()}/${encodeURIComponent(rule.name)}/edit`"><bdi>{{ rule.name }}</bdi></RouterLink>
            <p v-if="!rule.accepted && rule.problem" class="p-error"><bdi>{{ rule.problem }}</bdi></p></td>
          <td>{{ t(rule.active ? 'setup.yes' : 'setup.no') }}</td>
          <td><bdi>{{ state.location(rule) }}</bdi></td>
          <td><bdi>{{ modified(rule.modifiedAt) }}</bdi></td>
          <td><button type="button" :aria-label="t('setup.deleteNamed', { name: rule.name })" @click="askDelete(rule)">{{ t('setup.delete') }}</button></td>
        </tr></tbody>
      </table>
    </div>
    <p v-else-if="!state.loading && !state.error" role="status">{{ t('setup.noRules') }}</p>
    <LoadingSpinner v-if="state.loading && state.rules.length" inline />
    <AppModal ref="confirm" :title="t('setup.deleteTitle')" :busy="state.deleting" :error="state.deleteError" initial-focus="[data-initial]" @close="closeConfirm">
      <p>{{ t('setup.deleteConfirm', { name: pending?.name ?? '' }) }}</p>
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
