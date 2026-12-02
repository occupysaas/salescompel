<script setup lang="ts">
import { actionAnnouncement } from './app/announcements';
import { t } from './i18n';
</script>
<template>
  <RouterView />
  <p class="p-sr-only" role="status" aria-live="polite" aria-atomic="true">{{ actionAnnouncement ? t(actionAnnouncement) : '' }}</p>
  <p id="route-announcement" class="p-sr-only" role="status" aria-live="polite" aria-atomic="true"></p>
</template>
