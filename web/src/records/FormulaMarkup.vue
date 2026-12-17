<script setup lang="ts">
// A Text formula value: a HYPERLINK or IMAGE result is built as an element, never inserted as HTML.
import { computed } from 'vue';
import { t } from '../i18n';
import { parseMarkup } from './formula-markup.ts';
const props = defineProps<{ value: string; dir?: string }>();
const markup = computed(() => parseMarkup(props.value));
</script>
<template>
  <a v-if="markup.kind === 'link'" :href="markup.href" :target="markup.target" rel="noopener noreferrer"><bdi>{{ markup.text }}</bdi><span v-if="markup.target === '_blank'" class="p-sr-only"> {{ t('field.opensInNewTab') }}</span></a>
  <img v-else-if="markup.kind === 'image'" :src="markup.src" :alt="markup.alt" :height="markup.height" :width="markup.width" />
  <bdi v-else :dir="dir">{{ markup.text }}</bdi>
</template>
