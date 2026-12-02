<script setup lang="ts">
import { actionAnnouncement } from './app/announcements';
import { t } from './i18n';
</script>
<template>
  <RouterView />
  <p class="app-announcement" role="status" aria-live="polite" aria-atomic="true">{{ actionAnnouncement ? t(actionAnnouncement) : '' }}</p>
  <p id="route-announcement" class="app-announcement" role="status" aria-live="polite" aria-atomic="true"></p>
</template>
<style>
.app-announcement { position: absolute; inline-size: 1px; block-size: 1px; padding: 0; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
</style>
