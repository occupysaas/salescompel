<script setup lang="ts">
import { onMounted, ref, useId } from 'vue';
import { t } from '../i18n';
import type { RecordTypeInfo } from './record-type.ts';

const props = defineProps<{ options: RecordTypeInfo[] }>();
const emit = defineEmits<{ cancel: []; choose: [id: string] }>();
const group = useId(), title = useId();
const selected = ref((props.options.find(type => type.defaultRecordTypeMapping) ?? props.options[0]).recordTypeId);
const dialog = ref<HTMLDialogElement>();
onMounted(() => {
  dialog.value?.showModal();
  dialog.value?.querySelector<HTMLInputElement>('input:checked')?.focus();
});
</script>
<template>
  <dialog ref="dialog" :aria-labelledby="title" @cancel.prevent="emit('cancel')">
    <header>
      <h2 :id="title">{{ t('recordType.choose') }}</h2>
      <button type="button" :aria-label="t('action.close')" @click="emit('cancel')">×</button>
    </header>
    <div class="options">
      <fieldset>
        <legend>{{ t('recordType.label') }}</legend>
        <div v-for="type in options" :key="type.recordTypeId">
          <input :id="group + type.recordTypeId" type="radio" :name="group" :value="type.recordTypeId"
            :checked="selected === type.recordTypeId" @change="selected = type.recordTypeId" />
          <label :for="group + type.recordTypeId"><bdi>{{ type.name }}</bdi></label>
        </div>
      </fieldset>
    </div>
    <footer>
      <button type="button" @click="emit('cancel')">{{ t('action.cancel') }}</button>
      <button type="button" class="p-primary" @click="emit('choose', selected)">{{ t('recordType.next') }}</button>
    </footer>
  </dialog>
</template>
<style scoped>
dialog { color: inherit; background: var(--p-bg, Canvas); border: 1px solid currentColor; border-radius: .5rem; inline-size: min(36rem, 90vw); }
dialog[open] { display: flex; flex-direction: column; gap: 1rem; }
dialog::backdrop { background: rgb(0 0 0 / .45); }
header, footer { display: flex; align-items: center; gap: .5rem; }
header { justify-content: space-between; }
footer { justify-content: flex-end; }
.options { overflow-y: auto; }
</style>
