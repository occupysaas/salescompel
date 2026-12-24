<script setup lang="ts">
import { ref, watch, nextTick, computed } from "vue";
import { useRoute, useRouter } from "vue-router";
import { t } from "../i18n";
import { usePreferencesStore } from "../stores/preferences";
import { sessionEndedRedirect } from './routing';
import { signOut } from "../session";
import "./app.css";
import GlobalSearch from "../search/GlobalSearch.vue";
import AppNavigation from "./AppNavigation.vue";
import HeaderControls from "./HeaderControls.vue";
import { docsURL } from "./links";
import { layers, pageRoute, detailRoute } from "./route-modal";
import { isModal, type RouteLike } from "./modal-layers";
const route = useRoute(),
  router = useRouter();
// The page stays mounted under any modal routes; modals render after it.
const page = computed(() => (layers.value ? pageRoute.value : route));
const modalRoutes = computed(() =>
  [detailRoute.value, route].filter((r): r is NonNullable<typeof r> => !!r && isModal(r as unknown as RouteLike)),
);
// Keep the mounted screen when a successful start replaces its address.
const modalKey = (path: string) => /^\/flow(?:-run)?\//.test(path) ? 'flow-runner' : path;
const preferences = usePreferencesStore();
const open = ref(false),
  menuButton = ref<HTMLButtonElement>();
const main = ref<HTMLElement>();
const navigation = ref<InstanceType<typeof AppNavigation>>(),
  showButton = ref<HTMLButtonElement>();
async function setSidebar(collapsed: boolean) {
  preferences.setSidebarCollapsed(collapsed);
  await nextTick();
  if (collapsed) showButton.value?.focus();
  else navigation.value?.focusHide();
}
const loadError = ref("");
async function close() {
  open.value = false;
  await nextTick();
  menuButton.value?.focus();
}
watch(
  () => route.fullPath,
  () => { open.value = false; },
);
async function logout() {
  const target = sessionEndedRedirect(route, 'signedOut', true);
  try { await signOut(); }
  catch { if (target) await router.replace(target); }
}
</script>
<template>
  <div class="preview-app" :class="{ 'p-sidebar-hidden': preferences.sidebarCollapsed }" @keydown.esc="open && close()">
    <a class="p-skip" href="#main" @click.prevent="main?.focus()">{{
      t("preview.skip")
    }}</a>
    <header class="p-header">
      <div class="p-header-start">
        <button
          ref="showButton"
          class="p-sidebar-show"
          aria-expanded="false"
          aria-controls="app-nav"
          :aria-label="t('app.showNavigation')"
          @click="setSidebar(false)"
        >☰</button>
        <RouterLink class="p-brand" to="/"
          >SALES<span>COMPEL</span><span class="p-brand-dot">.</span></RouterLink
        >
        <p v-if="navigation?.areaLabel" class="p-area">{{ t(navigation.areaLabel) }}</p>
      </div>
      <GlobalSearch />
      <HeaderControls @sign-out="logout" @error="loadError = $event" />
      <button
        ref="menuButton"
        class="p-menu"
        :aria-expanded="open"
        aria-controls="app-nav"
        :aria-label="t(open ? 'preview.closeNav' : 'preview.openNav')"
        @click="open = !open"
      >☰</button>
    </header>
    <div class="p-frame">
      <aside id="app-nav" class="p-sidebar" :class="{ 'p-open': open }">
        <AppNavigation ref="navigation" @hide="setSidebar(true)" />
        <div class="p-sidebar-bottom"><RouterLink to="/recycle-bin">{{ t("nav.recycleBin") }}</RouterLink><a class="p-drawer-docs" :href="docsURL" target="_blank" rel="noopener noreferrer">{{ t("nav.docs") }}</a></div>
      </aside>
      <main id="main" ref="main" class="p-main" tabindex="-1">
        <p v-if="loadError" role="alert" class="p-error">{{ t(loadError) }}</p>
        <RouterView :route="page" v-slot="{ Component }">
          <component :is="Component" :key="page.path" />
        </RouterView>
        <RouterView v-for="r in modalRoutes" :key="modalKey(r.path)" :route="r" />
      </main>
    </div>
  </div>
</template>
