<script setup lang="ts">
// Setup → Email access: which email may leave the organization, whether bounces come back to a mailbox,
// and the modal that changes the level. The modal's address is the page's own query (accessLevel=edit), as
// the failed interviews page's recipients form is.
import { computed, onBeforeUnmount, onMounted, reactive, ref, useId, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import { t } from '../i18n';
import { onSessionEnded } from '../session.ts';
import { go, layers, pageRoute } from '../app/route-modal.ts';
import { useModalLeaveGuard } from '../app/modal-leave-guard.ts';
import { usePageUpdate } from '../app/page-update.ts';
import AppModal from '../app/AppModal.vue';
import LoadingSpinner from '../app/LoadingSpinner.vue';
import RequestError from '../app/RequestError.vue';
import { resetEmailSettings } from '../records/email-state.ts';
import { ACCESS_LEVELS, EmailDeliverabilityState, emailDeliverabilityApi, explainKey, levelKey, lowers, type AccessLevel } from './email-deliverability-api.ts';
const props = defineProps<{ state?: EmailDeliverabilityState }>();
const state = reactive(props.state ?? new EmailDeliverabilityState(emailDeliverabilityApi(), t)) as EmailDeliverabilityState;
if (!props.state) void state.load();
const id = useId();
const modal = ref<InstanceType<typeof AppModal>>();
const opened = ref(false), choice = ref<AccessLevel>('all');
const stored = computed(() => state.settings?.accessLevel);
const dirty = computed(() => opened.value && choice.value !== stored.value);
const lower = computed(() => !!stored.value && lowers(stored.value, choice.value));
const route = useRoute(), router = useRouter();
const updatePage = usePageUpdate();
// The page's own route, even while a detail modal is open over it.
const page = computed(() => (layers.value ? pageRoute.value : route));
const editing = computed(() => page.value.query.accessLevel === 'edit');
// Opens once the setting has loaded, so a reload or a direct link starts from the stored level.
function follow() {
  if (editing.value && state.settings && !opened.value && !layers.value) open();
  else if (!editing.value && opened.value) { opened.value = false; modal.value?.close(); }
}
onMounted(follow);
watch([editing, () => state.settings, layers], follow, { flush: 'post' });
function open() {
  choice.value = state.settings?.accessLevel ?? 'all';
  state.saveError = ''; opened.value = true;
  modal.value?.open();
  void updatePage();
}
const change = () => router.push({ path: page.value.path, query: { ...page.value.query, accessLevel: 'edit' } });
async function close() {
  if (!editing.value) return;
  const { accessLevel: _, ...query } = page.value.query;
  await go(router.resolve({ path: page.value.path, query }).fullPath);
}
const ended = ref(false);
onBeforeUnmount(onSessionEnded(() => { ended.value = true; }));
const { discard, closed } = useModalLeaveGuard({ requestClose: async () => await modal.value?.requestClose() ?? true, dirty: () => dirty.value, close, skip: () => ended.value });
async function save() {
  if (choice.value !== stored.value && await state.save(choice.value)) {
    resetEmailSettings();
    await discard();
  }
}
</script>
<template>
  <section :aria-busy="state.loading">
    <nav :aria-label="t('setup.breadcrumb')"><RouterLink to="/setup">{{ t('setup.title') }}</RouterLink> › {{ t('setup.emailDeliverability.title') }}</nav>
    <h1 tabindex="-1">{{ t('setup.emailDeliverability.title') }}</h1>
    <p>{{ t('setup.emailDeliverability.hint') }}</p>
    <LoadingSpinner v-if="state.loading" />
    <p v-else-if="state.error" class="p-error" role="alert"><RequestError :code="state.error" bare />
      <button type="button" @click="state.load()">{{ t('app.retry') }}</button></p>
    <template v-else-if="state.settings">
      <p data-current>{{ t('setup.emailDeliverability.current') }}{{ ' ' }}<strong>{{ t(levelKey(state.settings.accessLevel)) }}</strong>{{ ' ' }}
        <button type="button" @click="change">{{ t('setup.emailDeliverability.change') }}</button></p>
      <dl>
        <template v-for="level in ACCESS_LEVELS" :key="level"><dt>{{ t(levelKey(level)) }}</dt><dd>{{ t(explainKey(level)) }}</dd></template>
      </dl>
      <h2>{{ t('setup.emailDeliverability.bounceTitle') }}</h2>
      <p data-mailbox>{{ t(state.settings.bounceMailbox ? 'setup.emailDeliverability.mailboxOn' : 'setup.emailDeliverability.mailboxOff') }}</p>
    </template>
    <AppModal ref="modal" :title="t('setup.emailDeliverability.editTitle')" :busy="state.saving" :dirty="dirty" :error="state.saveError" @close="closed">
      <form :id="`${id}-form`" @submit.prevent="save">
        <fieldset :disabled="state.saving">
          <legend>{{ t('setup.emailDeliverability.choose') }}</legend>
          <div v-for="level in ACCESS_LEVELS" :key="level" class="choice">
            <input :id="`${id}-${level}`" type="radio" :name="`${id}-level`" :value="level" :checked="choice === level" :aria-describedby="`${id}-${level}-hint`" @change="choice = level" />
            <label :for="`${id}-${level}`">{{ t(levelKey(level)) }}</label>
            <p :id="`${id}-${level}-hint`" class="hint">{{ t(explainKey(level)) }}</p>
          </div>
        </fieldset>
        <p class="lower" role="status" data-lower>{{ lower ? t('setup.emailDeliverability.lowerWarning') : '' }}</p>
      </form>
      <template #footer>
        <button type="button" :disabled="state.saving" @click="discard">{{ t('action.cancel') }}</button>
        <button type="submit" class="p-primary" :form="`${id}-form`" :disabled="state.saving || choice === stored">{{ t('action.save') }}</button>
      </template>
    </AppModal>
  </section>
</template>
<style scoped>
fieldset { border: 0; margin: 0; padding: 0; display: grid; gap: .5rem; }
legend { font-weight: 600; margin-block-end: .5rem; }
input[type="radio"] { margin-inline-end: .5rem; }
.hint { margin: 0; padding-inline-start: 1.5rem; color: var(--p-muted); font-size: .875rem; }
.lower { font-weight: 600; margin-block: .75rem 0; }
dt { font-weight: 600; }
dd { margin-inline-start: 0; margin-block-end: .5rem; }
</style>
