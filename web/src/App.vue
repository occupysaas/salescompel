<template>
  <RouterView />
  <p id="route-announcement" class="app-announcement" role="status" aria-live="polite" aria-atomic="true"></p>
</template>
<style>
.app-announcement { position: absolute; width: 1px; height: 1px; padding: 0; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
</style>
