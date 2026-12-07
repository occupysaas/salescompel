<script setup lang="ts">
import { ref, onMounted, useSlots } from 'vue';
import ModalShell from './ModalShell.vue';
import LeaveDialog from '../records/LeaveDialog.vue';

defineOptions({ inheritAttrs: false });
const props = defineProps<{ title: string; size?: 'standard' | 'full'; busy?: boolean; initialFocus?: string; error?: string; errorCode?: string; titleDetail?: string; dirty?: boolean; openOnMount?: boolean }>();
const emit = defineEmits<{ close: [] }>();
const slots = useSlots();
const shell = ref<InstanceType<typeof ModalShell>>(), leave = ref<InstanceType<typeof LeaveDialog>>();

// The X path: asks first when there are unsaved changes. Resolves true when the modal asked to close.
async function requestClose(): Promise<boolean> {
  if (props.busy) return false;
  if (props.dirty && !(await leave.value?.ask())) { shell.value?.focusClose(); return false; }
  emit('close');
  return true;
}
onMounted(() => { if (props.openOnMount) shell.value?.open(); });
defineExpose({ open: () => shell.value?.open(), close: () => shell.value?.close(), requestClose });
</script>
<template>
  <ModalShell ref="shell" :title="title" :size="size" :busy="busy" :initial-focus="initialFocus" :error="error" :error-code="errorCode" :title-detail="titleDetail" @close="requestClose">
    <slot />
    <template v-if="slots.actions" #actions><slot name="actions" /></template>
    <template v-if="slots.footer" #footer><slot name="footer" /></template>
  </ModalShell>
  <LeaveDialog ref="leave" />
</template>
