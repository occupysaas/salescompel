<script setup lang="ts">
import { t } from '../i18n';
</script>
<template><section class="p-panel"><h1 tabindex="-1">{{ t('app.notFound') }}</h1><p>{{ t('app.notFoundHint') }}</p><RouterLink to="/">{{ t('app.home') }}</RouterLink></section></template>
