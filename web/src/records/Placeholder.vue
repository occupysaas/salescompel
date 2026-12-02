<script setup lang="ts">
import { t } from '../i18n';
defineProps<{ object: string; id?: string; relationship?: string }>();
</script>
<template><section class="p-panel"><h1 tabindex="-1"><bdi>{{ object }}</bdi></h1><p>{{ t('app.placeholder') }}</p><p v-if="id"><bdi dir="ltr">{{ id }}</bdi></p><p v-if="relationship"><bdi>{{ relationship }}</bdi></p></section></template>
