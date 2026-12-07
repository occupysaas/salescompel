<script setup lang="ts">
import { onMounted, ref, useId } from 'vue';
import { t } from '../i18n';
import type { RecordTypeInfo } from './record-type.ts';

// The first step inside the New modal: choose a record type, then Next shows the form.
const props = defineProps<{ options: RecordTypeInfo[] }>();
const emit = defineEmits<{ cancel: []; choose: [id: string] }>();
const group = useId();
const selected = ref((props.options.find(type => type.defaultRecordTypeMapping) ?? props.options[0]).recordTypeId);
const root = ref<HTMLElement>();
onMounted(() => { root.value?.querySelector<HTMLInputElement>('input:checked')?.focus(); });
</script>
<template>
  <div ref="root" class="record-type-picker">
    <fieldset>
      <legend>{{ t('recordType.choose') }}</legend>
      <div v-for="type in options" :key="type.recordTypeId">
        <input :id="group + type.recordTypeId" type="radio" :name="group" :value="type.recordTypeId"
          :checked="selected === type.recordTypeId" @change="selected = type.recordTypeId" />
        <label :for="group + type.recordTypeId"><bdi>{{ type.name }}</bdi></label>
      </div>
    </fieldset>
    <div class="picker-actions">
      <button type="button" @click="emit('cancel')">{{ t('action.cancel') }}</button>
      <button type="button" class="p-primary" @click="emit('choose', selected)">{{ t('recordType.next') }}</button>
    </div>
  </div>
</template>
<style scoped>
fieldset { border: 0; padding: 0; margin: 0 0 1rem; }
legend { font-weight: 600; margin-block-end: .5rem; }
.picker-actions { display: flex; justify-content: flex-end; gap: .5rem; }
</style>
