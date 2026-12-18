<script setup lang="ts">
// The Lead form's choice to run the active assignment rule when the record is saved (D76-12). The form
// shows it only when the server offers it; unchecked, the save asks the server not to assign.
import { useId } from 'vue';
import { t } from '../i18n';
defineProps<{ modelValue: boolean; disabled?: boolean }>();
const emit = defineEmits<{ 'update:modelValue': [value: boolean] }>();
const id = useId();
</script>
<template>
  <div class="checkbox assign-rule">
    <input :id="id" type="checkbox" :checked="modelValue" :disabled="disabled"
      @change="emit('update:modelValue', ($event.target as HTMLInputElement).checked)" />
    <label :for="id">{{ t('record.assignRule') }}</label>
  </div>
</template>
<style scoped>
.assign-rule { display: flex; align-items: center; gap: .5rem; margin-block: 1rem 0; }
.assign-rule.checkbox label[for] { margin: 0; }
</style>
