<script setup lang="ts">
import { computed } from 'vue';
import { t } from '../i18n';
import { viewGroups } from './list-view-state.ts';
import type { ListView } from './list-views.ts';
const props = defineProps<{
  views: ListView[];
  selected: string;
  disabled: boolean;
}>();
const emit = defineEmits<{ select: [id: string] }>();
const groups = computed(() => viewGroups(props.views));
</script>
<template>
  <label
    >{{ t('listView.picker') }}
    <select
      :aria-label="t('listView.picker')"
      :value="selected"
      :disabled="disabled"
      @change="emit('select', ($event.target as HTMLSelectElement).value)"
    >
      <template v-for="group in groups" :key="group.key">
        <optgroup v-if="group.views.length" :label="t(group.key)">
          <option v-for="view in group.views" :key="view.id" :value="view.id">
            {{ view.label }}
          </option>
        </optgroup>
      </template>
    </select>
  </label>
</template>
