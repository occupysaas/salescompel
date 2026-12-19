<script setup lang="ts">
import { useId } from 'vue';
import { t } from '../i18n';
import type { TemplateState } from './email-template-state.ts';

// The template's name and subject are shown as text only, never as markup.
const props = defineProps<{ state: Pick<TemplateState, keyof TemplateState>; disabled?: boolean }>();
const emit = defineEmits<{ removed: [] }>();
const id = useId();
function choose(event: Event) { props.state.choose((event.target as HTMLSelectElement).value); }
function remove() { props.state.remove(); emit('removed'); }
</script>
<template>
  <label :for="id">{{ t('email.template') }}</label>
  <select :id="id" :value="state.chosenId" :disabled="disabled || state.loading" :aria-busy="state.loading || undefined" @change="choose">
    <option value="">{{ t('email.noTemplate') }}</option>
    <optgroup v-for="group in state.groups" :key="group.folder" :label="group.folder || t('email.noFolder')">
      <option v-for="template in group.templates" :key="template.id" :value="template.id">{{ template.name }}</option>
    </optgroup>
  </select>
  <p v-if="state.error" class="email-note">{{ t('email.templatesError') }}</p>
  <div v-if="state.chosen" class="email-chosen">
    <dl>
      <dt>{{ t('email.template') }}</dt><dd><bdi>{{ state.chosen.name }}</bdi></dd>
      <dt>{{ t('email.subject') }}</dt><dd><bdi>{{ state.chosen.subject }}</bdi></dd>
    </dl>
    <p class="email-note">{{ t('email.templateNote') }}</p>
    <button type="button" :disabled="disabled" @click="remove">{{ t('email.removeTemplate') }}</button>
  </div>
</template>
<style scoped>
.email-chosen dl { display: grid; grid-template-columns: auto 1fr; gap: .25rem .75rem; margin: .5rem 0; }
.email-chosen dt { font-weight: 600; }
.email-chosen dd { margin: 0; overflow-wrap: anywhere; }
.email-note { margin: .25rem 0; font-size: .875rem; }
</style>
