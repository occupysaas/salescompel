<script setup lang="ts">
// One territory: a full-page modal over Setup → Territories (docs/ui-ux.md) with its access levels, the users
// assigned to it and the accounts in it. Users and accounts are assigned and removed here while the model is
// not archived. It closes from its X, Escape or the footer's Close.
import { computed, onBeforeUnmount, reactive, ref, useId, watch } from 'vue';
import { t } from '../i18n';
import { useRouteModal } from '../app/route-modal.ts';
import AppModal from '../app/AppModal.vue';
import LoadingSpinner from '../app/LoadingSpinner.vue';
import RequestError from '../app/RequestError.vue';
import { TerritoryDetailState } from './territory-state.ts';
import { territoryPage, type TerritoryAccount, type TerritoryUser } from './territories-api.ts';
const props = defineProps<{ id: string; state?: TerritoryDetailState }>();
const state = reactive(props.state ?? new TerritoryDetailState(t));
const { close } = useRouteModal();
const formId = useId();
watch(() => props.id, value => { if (!props.state) void state.load(value); }, { immediate: true });
onBeforeUnmount(() => state.cancel());
const title = computed(() => state.detail?.territory.name || t('setup.territories.territory'));
const level = (value: string) => ['None', 'Read', 'Edit', 'All'].includes(value) ? t(`setup.territories.level.${value}`) : value;
const stateName = (value: string) => ['Planning', 'Active', 'Archived'].includes(value) ? t(`setup.territories.state.${value}`) : value;
const confirm = ref<InstanceType<typeof AppModal>>();
const pending = ref<TerritoryUser | TerritoryAccount | null>(null);
function askRemove(row: TerritoryUser | TerritoryAccount) {
  state.actionError = '';
  pending.value = row;
  confirm.value?.open();
}
function closeConfirm() { confirm.value?.close(); pending.value = null; }
async function remove() {
  const row = pending.value;
  if (row && await ('userId' in row ? state.removeUser(row) : state.removeAccount(row))) closeConfirm();
}
</script>
<template>
  <AppModal size="full" :title="title" :busy="state.busy" :error="pending ? '' : state.actionError" open-on-mount @close="close()">
    <section :aria-busy="state.loading">
      <p v-if="state.loadError" role="alert" class="p-error"><RequestError :code="state.loadError" bare />
        <button type="button" @click="state.load(props.id)">{{ t('app.retry') }}</button></p>
      <p v-if="state.missing" role="alert" class="p-error">{{ t('setup.territories.missing') }}</p>
      <LoadingSpinner v-if="state.loading && !state.detail" />
      <template v-else-if="state.detail">
        <dl class="facts">
          <dt>{{ t('setup.territories.model') }}</dt><dd><bdi>{{ state.detail.modelName }}</bdi> ({{ stateName(state.detail.modelState) }})</dd>
          <dt>{{ t('setup.territories.type') }}</dt><dd><bdi>{{ state.detail.territory.type }}</bdi></dd>
          <dt>{{ t('setup.territories.accountAccess') }}</dt><dd>{{ level(state.detail.territory.accountAccess) }}</dd>
          <dt>{{ t('setup.territories.opportunityAccess') }}</dt><dd>{{ level(state.detail.territory.opportunityAccess) }}</dd>
          <dt>{{ t('setup.territories.contactAccess') }}</dt><dd>{{ level(state.detail.territory.contactAccess) }}</dd>
          <dt>{{ t('setup.territories.caseAccess') }}</dt><dd>{{ level(state.detail.territory.caseAccess) }}</dd>
        </dl>
        <p v-if="state.detail.modelState !== 'Active'">{{ t('setup.territories.notActiveNote') }}</p>

        <h3>{{ t('setup.territories.users') }}</h3>
        <div v-if="state.detail.users.length" class="p-table-wrap">
          <table>
            <caption>{{ t('setup.territories.users') }}</caption>
            <thead><tr><th scope="col">{{ t('setup.territories.name') }}</th><th scope="col">{{ t('setup.territories.username') }}</th>
              <th scope="col">{{ t('setup.territories.role') }}</th><th v-if="state.editable" scope="col">{{ t('setup.territories.actions') }}</th></tr></thead>
            <tbody><tr v-for="user in state.detail.users" :key="user.id">
              <th scope="row"><bdi>{{ user.name || user.userId }}</bdi></th>
              <td><bdi dir="ltr">{{ user.username }}</bdi></td>
              <td><bdi>{{ user.role }}</bdi></td>
              <td v-if="state.editable"><button type="button" :disabled="state.busy" :aria-label="t('setup.territories.removeNamed', { name: user.name || user.username })" @click="askRemove(user)">{{ t('setup.territories.remove') }}</button></td>
            </tr></tbody>
          </table>
        </div>
        <p v-else>{{ t('setup.territories.noUsers') }}</p>
        <p v-if="state.detail.moreUsers">{{ t('setup.territories.more', { count: territoryPage }) }}</p>
        <form v-if="state.editable" class="assign" @submit.prevent="state.addUser()">
          <p><label :for="`${formId}-username`">{{ t('setup.territories.username') }}</label>
            <input :id="`${formId}-username`" v-model="state.username" type="text" autocomplete="off" dir="ltr" :disabled="state.busy"></p>
          <p><label :for="`${formId}-role`">{{ t('setup.territories.roleOptional') }}</label>
            <input :id="`${formId}-role`" v-model="state.role" type="text" maxlength="255" autocomplete="off" :disabled="state.busy"></p>
          <button type="submit" :disabled="state.busy">{{ t('setup.territories.assignUser') }}</button>
        </form>

        <h3>{{ t('setup.territories.accounts') }}</h3>
        <div v-if="state.detail.accounts.length" class="p-table-wrap">
          <table>
            <caption>{{ t('setup.territories.accounts') }}</caption>
            <thead><tr><th scope="col">{{ t('setup.territories.account') }}</th><th scope="col">{{ t('setup.territories.method') }}</th>
              <th v-if="state.editable" scope="col">{{ t('setup.territories.actions') }}</th></tr></thead>
            <tbody><tr v-for="account in state.detail.accounts" :key="account.id">
              <th scope="row"><bdi>{{ account.name || account.accountId }}</bdi></th>
              <td>{{ t(account.byRule ? 'setup.territories.byRule' : 'setup.territories.byHand') }}</td>
              <td v-if="state.editable"><button type="button" :disabled="state.busy" :aria-label="t('setup.territories.removeNamed', { name: account.name || account.accountId })" @click="askRemove(account)">{{ t('setup.territories.remove') }}</button></td>
            </tr></tbody>
          </table>
        </div>
        <p v-else>{{ t('setup.territories.noAccounts') }}</p>
        <p v-if="state.detail.moreAccounts">{{ t('setup.territories.more', { count: territoryPage }) }}</p>
        <form v-if="state.editable" class="assign" @submit.prevent="state.addAccount()">
          <p><label :for="`${formId}-account`">{{ t('setup.territories.accountName') }}</label>
            <input :id="`${formId}-account`" v-model="state.accountName" type="text" autocomplete="off" :disabled="state.busy"></p>
          <button type="submit" :disabled="state.busy">{{ t('setup.territories.assignAccount') }}</button>
        </form>
      </template>
    </section>
    <template #footer>
      <button type="button" :disabled="state.busy" @click="close()">{{ t('action.close') }}</button>
    </template>
  </AppModal>
  <AppModal ref="confirm" :title="t('setup.territories.remove')" :busy="state.busy" :error="pending ? state.actionError : ''" initial-focus="[data-initial]" @close="closeConfirm">
    <p v-if="pending">{{ t('setup.territories.removeConfirm', { name: pending.name || ('userId' in pending ? pending.username : pending.accountId) }) }}</p>
    <template #footer>
      <button type="button" data-initial :disabled="state.busy" @click="closeConfirm">{{ t('action.cancel') }}</button>
      <button type="button" class="p-danger" :disabled="state.busy" @click="remove">{{ t('setup.territories.remove') }}</button>
    </template>
  </AppModal>
</template>
<style scoped>
th, td { text-align: start; }
th[scope="row"] { font-weight: normal; }
.facts { display: grid; grid-template-columns: max-content 1fr; gap: .25rem 1rem; margin: 0 0 1rem; }
.facts dt { font-weight: 600; }
.facts dd { margin: 0; }
.assign { display: flex; align-items: end; gap: 1rem; flex-wrap: wrap; margin-block: .75rem 1.5rem; }
.assign p { margin: 0; display: grid; gap: .25rem; }
</style>
