<script setup lang="ts">
import { ref, watch, nextTick, computed, onMounted } from "vue";
import { useRoute, useRouter } from "vue-router";
import { t, languages } from "../i18n";
import { usePreferencesStore, type Theme } from "../stores/preferences";
import { sessionEndedRedirect } from './routing';
import { signOut } from "../session";
import { objects, catalogLoading } from "./catalog";
import LoadingSpinner from "./LoadingSpinner.vue";
import "./app.css";
import GlobalSearch from "../search/GlobalSearch.vue";
import NavItem from "./NavItem.vue";
import { navigation as inventory, forecastNavigation, liveNavigation, setupNavigation } from "./navigation";
import { setupAllowed, checkSetupAccess } from "../setup/setup-access";
import { layers, pageRoute, detailRoute } from "./route-modal";
import { isModal, type RouteLike } from "./modal-layers";
const route = useRoute(),
  router = useRouter();
const navigation = computed(() => liveNavigation(inventory, objects.value, setupAllowed.value));
const setupItem = computed(() => setupNavigation(setupAllowed.value));
const forecastItem = computed(() => forecastNavigation(objects.value));
onMounted(() => { void checkSetupAccess(); });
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
const hideButton = ref<HTMLButtonElement>(),
  showButton = ref<HTMLButtonElement>();
async function setSidebar(collapsed: boolean) {
  preferences.setSidebarCollapsed(collapsed);
  await nextTick();
  (collapsed ? showButton : hideButton).value?.focus();
}
const loadError = ref("");
const names: Record<string, string> = {
  en_US: "English",
  fr: "Français",
  de: "Deutsch",
  pt_BR: "Português (Brasil)",
  iw: "עברית",
};
async function close() {
  open.value = false;
  await nextTick();
  menuButton.value?.focus();
}
watch(
  () => route.fullPath,
  () => { open.value = false; },
);
async function chooseLocale(event: Event) {
  try {
    await preferences.setLocale((event.target as HTMLSelectElement).value);
    loadError.value = "";
  } catch {
    loadError.value = "preview.languageError";
  }
}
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

      <GlobalSearch />
      <div class="p-preferences">
        <label
          ><span aria-hidden="true">◎ </span>{{ t("language.label")
          }}<select :value="preferences.locale" @change="chooseLocale">
            <option
              v-for="lang in languages"
              :key="lang.code"
              :value="lang.code"
            >
              {{ names[lang.code] ?? lang.code }}
            </option>
          </select></label
        >
        <label
          >{{ t("preview.theme")
          }}<select
            :value="preferences.theme"
            @change="
              preferences.setTheme(
                ($event.target as HTMLSelectElement).value as Theme,
              )
            "
          >
            <option value="system">{{ t("preview.system") }}</option>
            <option value="light">{{ t("preview.light") }}</option>
            <option value="dark">{{ t("preview.dark") }}</option>
          </select></label
        >
      </div>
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
        <div class="p-sidebar-top">
          <div class="p-nav-label">{{ t("preview.workspace") }}</div>
          <button
            ref="hideButton"
            class="p-sidebar-hide flip-rtl"
            aria-expanded="true"
            aria-controls="app-nav"
            :aria-label="t('app.hideNavigation')"
            @click="setSidebar(true)"
          ><svg aria-hidden="true" width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
            <path d="M4 4v16 M21 12H9 M15 6l-6 6 6 6" />
          </svg></button>
        </div>
        <nav :aria-label="t('preview.navigation')" :aria-busy="catalogLoading">
          <LoadingSpinner v-if="catalogLoading" inline />
          <ul class="p-nav-items">
            <NavItem
              v-for="item in navigation"
              :key="item.key"
              :item="item"
            />
            <NavItem v-if="forecastItem" :item="forecastItem" />
            <NavItem v-if="setupItem" :item="setupItem" />
          </ul>
        </nav>
        <div class="p-sidebar-bottom"><RouterLink to="/recycle-bin">{{ t("nav.recycleBin") }}</RouterLink><button @click="logout">{{ t("app.signOut") }}</button></div>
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
