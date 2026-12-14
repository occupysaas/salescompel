<script setup lang="ts">
// Create or edit one formula field: a full-page modal over the formula fields list (docs/ui-ux.md).
import { computed, onBeforeUnmount, reactive, ref, useId, watch } from 'vue';
import { t } from '../i18n';
import { useRouteModal } from '../app/route-modal.ts';
import { useModalLeaveGuard } from '../app/modal-leave-guard.ts';
import AppModal from '../app/AppModal.vue';
import LoadingSpinner from '../app/LoadingSpinner.vue';
import RequestError from '../app/RequestError.vue';
import { FieldEditorState } from './field-state.ts';
import { RETURN_TYPES } from './fields-api.ts';
const props = defineProps<{ object: string; name?: string; state?: FieldEditorState }>();
const state = reactive(props.state ?? new FieldEditorState(t));
const { close } = useRouteModal();
const modal = ref<InstanceType<typeof AppModal>>();
const id = useId();
const { discard, closed } = useModalLeaveGuard({ requestClose: async () => await modal.value?.requestClose() ?? false, dirty: () => state.dirty, close });
watch(() => [props.object, props.name], () => { if (!props.state) void state.load(props.object, props.name ? `${props.object}.${props.name}` : ''); }, { immediate: true });
onBeforeUnmount(() => state.cancel());
const locked = computed(() => state.loading || state.saving || !!state.loadError);
async function save() { if (await state.save()) await discard(); }
</script>
<template>
  <AppModal ref="modal" size="full" :title="t(name ? 'setup.editField' : 'setup.newField')" :title-detail="name" :dirty="state.dirty" :busy="state.saving" :error="state.saveError" open-on-mount @close="closed">
    <section :aria-busy="state.loading">
      <p v-if="state.loadError" role="alert" class="p-error"><RequestError :code="state.loadError" bare />
        <button type="button" @click="state.load(object, name ? `${object}.${name}` : '')">{{ t('app.retry') }}</button></p>
      <LoadingSpinner v-if="state.loading" />
      <form v-else :id="`${id}-form`" class="field-form" @submit.prevent="save">
        <fieldset :disabled="locked">
          <label :for="`${id}-label`">{{ t('setup.fieldLabel') }}</label>
          <input :id="`${id}-label`" v-model="state.form.label" required maxlength="40" />
          <label :for="`${id}-name`">{{ t('setup.fieldName') }}</label>
          <input :id="`${id}-name`" v-model="state.form.name" required maxlength="43" dir="ltr" spellcheck="false" :readonly="!!name" :aria-describedby="`${id}-name-hint`" />
          <p :id="`${id}-name-hint`" class="hint">{{ t('setup.fieldNameHint') }}</p>
          <label :for="`${id}-type`">{{ t('setup.returnType') }}</label>
          <select :id="`${id}-type`" v-model="state.form.returnType" @change="state.definitionChanged()">
            <option v-for="type in RETURN_TYPES" :key="type" :value="type">{{ t(`setup.type.${type}`) }}</option>
          </select>
          <template v-if="state.numeric">
            <label :for="`${id}-scale`">{{ t('setup.decimalPlaces') }}</label>
            <input :id="`${id}-scale`" v-model.number="state.form.scale" type="number" min="0" :max="state.form.precision" step="1" required />
          </template>
          <label :for="`${id}-formula`">{{ t('setup.formula') }}</label>
          <textarea :id="`${id}-formula`" v-model="state.form.formula" class="formula" rows="8" dir="ltr" spellcheck="false" required maxlength="3900" :aria-describedby="`${id}-formula-hint ${id}-syntax`" @input="state.definitionChanged()"></textarea>
          <p :id="`${id}-formula-hint`" class="hint">{{ t('setup.fieldFormulaHint') }}</p>
          <div :id="`${id}-syntax`" role="status" aria-live="polite" class="syntax" :class="{ 'p-error': state.checkStatus === 'problems' }">
            <p v-for="(message, i) in state.checkMessages()" :key="i"><bdi>{{ message }}</bdi></p>
          </div>
          <fieldset>
            <legend>{{ t('setup.blankHandling') }}</legend>
            <div><input :id="`${id}-zero`" v-model="state.form.blankAsZero" type="radio" :value="true" :name="`${id}-blanks`" @change="state.definitionChanged()" /><label :for="`${id}-zero`">{{ t('setup.blankAsZero') }}</label></div>
            <div><input :id="`${id}-blank`" v-model="state.form.blankAsZero" type="radio" :value="false" :name="`${id}-blanks`" @change="state.definitionChanged()" /><label :for="`${id}-blank`">{{ t('setup.blankAsBlank') }}</label></div>
          </fieldset>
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
.field-form > fieldset { display: grid; gap: .35rem; border: 0; padding: 0; max-inline-size: 48rem; }
.field-form label { font-weight: 600; }
.field-form fieldset fieldset label { font-weight: normal; margin-inline: .35rem .75rem; }
.formula { font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace; inline-size: 100%; }
.hint { margin: 0; color: var(--p-muted); font-size: .875rem; }
.syntax p { margin: 0; }
</style>
