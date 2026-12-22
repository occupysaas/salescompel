<script setup lang="ts">
import PersonIndicator from './PersonIndicator.vue';
import { ref, useId, watch } from 'vue';
import { t } from '../i18n';
import { objects } from '../app/catalog.ts';
import { lookupOptions } from './lookup-options.ts';
import LoadingSpinner from '../app/LoadingSpinner.vue';
const props = defineProps<{
  targets: string[]; initialTarget?: string; label: string; modelValue: string;
  disabled: boolean; required: boolean; fieldName: string; errorId?: string;
}>();
const emit = defineEmits<{ 'update:modelValue': [value: string] }>();
const uid = useId();
const target = ref('');
const options = ref<{ id: string; name: string; person?: boolean }[]>([]);
// The suggestions load in the background; a typed id works meanwhile.
const loading = ref(false);
watch(() => [props.targets, props.initialTarget], () => {
  target.value = props.initialTarget && props.targets.includes(props.initialTarget) ? props.initialTarget : props.targets[0] ?? '';
}, { immediate: true });
watch(target, async (object, _, cleanup) => {
  let current = true;
  cleanup(() => { current = false; });
  options.value = []; loading.value = true;
  const result = await lookupOptions(object, true);
  if (current) { options.value = result; loading.value = false; }
}, { immediate: true });
function changeTarget(event: Event) {
  target.value = (event.target as HTMLSelectElement).value;
  emit('update:modelValue', '');
}
</script>
<template>
  <div role="group" :aria-labelledby="uid + '-label'" :aria-busy="loading">
    <label :for="uid + '-type'">{{ t('activity.lookupType', { field: label }) }}</label>
    <select :id="uid + '-type'" :value="target" :disabled="disabled" @change="changeTarget">
      <option v-for="object in targets" :key="object" :value="object">{{ objects.find(o => o.name === object)?.label ?? object }}</option>
    </select>
    <label :id="uid + '-label'" :for="uid">{{ label }}</label>
    <input :id="uid" :data-field="fieldName" :value="modelValue" :list="uid + '-options'" dir="ltr"
      autocomplete="off" :required="required" :disabled="disabled" :placeholder="t('field.lookupManual')"
      :aria-invalid="errorId ? true : undefined" :aria-describedby="errorId"
      @input="emit('update:modelValue', ($event.target as HTMLInputElement).value)" />
    <LoadingSpinner v-if="loading" inline />
    <datalist :id="uid + '-options'"><option v-for="o in options" :key="o.id" :value="o.id">{{ o.name }}<PersonIndicator v-if="o.person" text-only /></option></datalist>
  </div>
</template>
