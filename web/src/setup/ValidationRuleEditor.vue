<script setup lang="ts">
// Create or edit one validation rule: a full-page modal over the rules list (docs/ui-ux.md).
import { computed, onBeforeUnmount, reactive, ref, useId, watch } from 'vue';
import { t, language, languages } from '../i18n';
import { useRouteModal } from '../app/route-modal.ts';
import { useModalLeaveGuard } from '../app/modal-leave-guard.ts';
import AppModal from '../app/AppModal.vue';
import LoadingSpinner from '../app/LoadingSpinner.vue';
import RequestError from '../app/RequestError.vue';
import { RuleEditorState } from './rule-state.ts';
const props = defineProps<{ object: string; name?: string; state?: RuleEditorState }>();
const state = reactive(props.state ?? new RuleEditorState(t));
const { close } = useRouteModal();
const modal = ref<InstanceType<typeof AppModal>>();
const id = useId();
const { discard, closed } = useModalLeaveGuard({ requestClose: async () => await modal.value?.requestClose() ?? false, dirty: () => state.dirty, close });
watch(() => [props.object, props.name], () => { if (!props.state) void state.load(props.object, props.name ? `${props.object}.${props.name}` : ''); }, { immediate: true });
onBeforeUnmount(() => state.cancel());
const locked = computed(() => state.loading || state.saving || !!state.loadError);
const number = (n: number) => new Intl.NumberFormat(languages.find(l => l.code === language.value)?.bcp47 ?? 'en-US').format(n);
async function save() { if (await state.save()) await discard(); }
</script>
<template>
  <AppModal ref="modal" size="full" :title="t(name ? 'setup.editRule' : 'setup.newRule')" :title-detail="name" :dirty="state.dirty" :busy="state.saving" :error="state.saveError" open-on-mount @close="closed">
    <section :aria-busy="state.loading">
      <p v-if="state.loadError" role="alert" class="p-error"><RequestError :code="state.loadError" bare />
        <button type="button" @click="state.load(object, name ? `${object}.${name}` : '')">{{ t('app.retry') }}</button></p>
      <LoadingSpinner v-if="state.loading" />
      <form v-else :id="`${id}-form`" class="rule-form" @submit.prevent="save">
        <fieldset :disabled="locked">
          <label :for="`${id}-name`">{{ t('setup.name') }}</label>
          <input :id="`${id}-name`" v-model="state.form.name" required maxlength="40" :aria-describedby="`${id}-name-hint`" />
          <p :id="`${id}-name-hint`" class="hint">{{ t('setup.nameHint') }}</p>
          <label :for="`${id}-description`">{{ t('setup.description') }}</label>
          <input :id="`${id}-description`" v-model="state.form.description" maxlength="1000" />
          <label :for="`${id}-formula`">{{ t('setup.formula') }}</label>
          <textarea :id="`${id}-formula`" v-model="state.form.formula" class="formula" rows="8" dir="ltr" spellcheck="false" required :aria-describedby="`${id}-formula-hint ${id}-syntax`" @input="state.formulaChanged()"></textarea>
          <p :id="`${id}-formula-hint`" class="hint">{{ t('setup.formulaHint') }}</p>
          <div :id="`${id}-syntax`" role="status" aria-live="polite" class="syntax" :class="{ 'p-error': state.checkStatus === 'problems' }">
            <p v-for="(message, i) in state.checkMessages()" :key="i"><bdi>{{ message }}</bdi></p>
          </div>
          <label :for="`${id}-message`">{{ t('setup.errorMessage') }}</label>
          <input :id="`${id}-message`" v-model="state.form.errorMessage" required maxlength="255" />
          <fieldset>
            <legend>{{ t('setup.showErrorAt') }}</legend>
            <div><input :id="`${id}-top`" v-model="state.location" type="radio" value="top" :name="`${id}-location`" /><label :for="`${id}-top`">{{ t('setup.topOfPage') }}</label></div>
            <div><input :id="`${id}-field`" v-model="state.location" type="radio" value="field" :name="`${id}-location`" /><label :for="`${id}-field`">{{ t('setup.field') }}</label>
              <label :for="`${id}-display`" class="p-sr-only">{{ t('setup.displayField') }}</label>
              <select :id="`${id}-display`" v-model="state.form.errorDisplayField" :disabled="state.location !== 'field'" :required="state.location === 'field'">
                <option value="">{{ t('setup.chooseField') }}</option>
                <option v-for="field in state.choices" :key="field.name" :value="field.name">{{ field.label }}</option>
              </select></div>
          </fieldset>
          <div><input :id="`${id}-active`" v-model="state.form.active" type="checkbox" /><label :for="`${id}-active`">{{ t('setup.active') }}</label></div>
          <div class="test">
            <button type="button" :disabled="state.testBlocked || state.testing || !state.form.formula.trim()" :aria-describedby="state.testBlocked ? `${id}-blocked` : undefined" @click="state.test()">{{ t('setup.test') }}</button>
            <p v-if="state.testBlocked" :id="`${id}-blocked`" class="hint">{{ t('setup.testBlocked') }}</p>
            <div role="status" aria-live="polite">
              <LoadingSpinner v-if="state.testing" inline quiet />
              <template v-if="state.testResult">
                <p>{{ t('setup.wouldReject', { failing: number(state.testResult.failing), total: number(state.testResult.total) }) }}</p>
                <ul v-if="state.testResult.records.length"><li v-for="record in state.testResult.records" :key="record.id">
                  <RouterLink :to="`/r/${encodeURIComponent(object)}/${encodeURIComponent(record.id)}`"><bdi>{{ record.name || record.id }}</bdi></RouterLink></li></ul>
              </template>
            </div>
            <div v-if="state.testError" role="alert" class="p-error"><p><RequestError :code="state.testError" bare /></p>
              <ul v-if="state.testProblems.length"><li v-for="(message, i) in state.testProblemMessages()" :key="i"><bdi>{{ message }}</bdi></li></ul></div>
          </div>
          <ul v-if="state.saveProblems.length" class="p-error"><li v-for="(message, i) in state.saveProblemMessages()" :key="i"><bdi>{{ message }}</bdi></li></ul>
        </fieldset>
      </form>
    </section>
    <template #footer>
      <button type="button" :disabled="state.saving" @click="discard">{{ t('action.cancel') }}</button>
      <button type="submit" class="p-primary" :form="`${id}-form`" :disabled="!state.canSave">{{ t('action.save') }}</button>
    </template>
  </AppModal>
</template>
<style scoped>
.rule-form > fieldset { display: grid; gap: .35rem; border: 0; padding: 0; max-inline-size: 48rem; }
.rule-form label { font-weight: 600; }
.rule-form fieldset fieldset label, .rule-form div > label { font-weight: normal; margin-inline: .35rem .75rem; }
.formula { font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace; inline-size: 100%; }
.hint { margin: 0; color: var(--p-muted); font-size: .875rem; }
.syntax p { margin: 0; }
.test { margin-block: .75rem; }
</style>
