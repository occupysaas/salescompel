<script setup lang="ts">
// The sidebar's navigation: a tile for each area, a small one beside Home that hides the sidebar,
// and the menu of the selected area below them.
import { computed, onMounted, ref, toRef } from "vue";
import { useI18n } from "vue-i18n";
import { objects, catalogLoading } from "./catalog";
import { isCurrentNavigation, liveNavigation, navigation } from "./navigation";
import { useNavArea } from "./sidebar";
import { pageRoute } from "./route-modal";
import { usePreferencesStore } from "../stores/preferences";
import { checkSetupAccess, setupAllowed } from "../setup/setup-access";
import LoadingSpinner from "./LoadingSpinner.vue";
import NavItem from "./NavItem.vue";
defineEmits<{ hide: [] }>();
const hideButton = ref<HTMLButtonElement[]>();
const { t } = useI18n({ useScope: "global" });
const areas = computed(() => liveNavigation(navigation, objects.value, setupAllowed.value));
const path = computed(() => pageRoute.value.path);
const { area, select } = useNavArea(areas, path, toRef(usePreferencesStore(), "navArea"));
// The header names the selected area.
const areaLabel = computed(() => areas.value.find((a) => a.key === area.value)?.label);
defineExpose({ areaLabel, focusHide: () => hideButton.value?.[0]?.focus() });
const open = computed(() => areas.value.find((a) => a.key === area.value && a.children));
onMounted(() => { void checkSetupAccess(); });
// The maintainer's own drawings.
const icons: Record<string, string> = {
  home: "M4 10.5 12 4l8 6.5V19a1 1 0 0 1-1 1h-4.5v-6h-5v6H5a1 1 0 0 1-1-1z",
  sales: "M4 17l5.5-5.5 3.5 3.5L20 8M15 8h5v5",
  service: "M4 14v-2a8 8 0 0 1 16 0v2M4.5 13h1A1.5 1.5 0 0 1 7 14.5v3A1.5 1.5 0 0 1 5.5 19h-1A1.5 1.5 0 0 1 3 17.5v-3A1.5 1.5 0 0 1 4.5 13zM18.5 13h1a1.5 1.5 0 0 1 1.5 1.5v3a1.5 1.5 0 0 1-1.5 1.5h-1a1.5 1.5 0 0 1-1.5-1.5v-3a1.5 1.5 0 0 1 1.5-1.5zM19 19a3 3 0 0 1-3 2.5h-3",
  marketing: "M4 10v4a1 1 0 0 0 1 1h3l9 4V5L8 9H5a1 1 0 0 0-1 1zM8 15l1.2 5H12l-1-3.6M20 10.5v3",
  settings: "M4 7h9M19 7h1M4 17h1M11 17h9M18.75 7a2.75 2.75 0 1 1-5.5 0 2.75 2.75 0 0 1 5.5 0zM10.75 17a2.75 2.75 0 1 1-5.5 0 2.75 2.75 0 0 1 5.5 0z",
};
</script>
<template>
  <nav :aria-label="t('preview.navigation')" :aria-busy="catalogLoading">
    <ul class="p-nav-tiles">
      <template v-for="item in areas" :key="item.key">
        <li>
          <RouterLink v-if="item.path" custom v-slot="{ href, navigate }" :to="item.path">
            <a :href="href" class="p-nav-tile" :class="{ 'p-selected': area === item.key }"
              :aria-current="isCurrentNavigation(item, path) ? 'page' : undefined" @click="select(item.key); navigate($event)">
              <svg aria-hidden="true" viewBox="0 0 24 24"><path :d="icons[item.key]" /></svg><span>{{ t(item.label) }}</span>
            </a>
          </RouterLink>
          <button v-else type="button" class="p-nav-tile" :class="{ 'p-selected': area === item.key }"
            :aria-expanded="area === item.key" aria-controls="app-nav-menu" @click="select(item.key)">
            <svg aria-hidden="true" viewBox="0 0 24 24"><path :d="icons[item.key]" /></svg><span>{{ t(item.label) }}</span>
          </button>
        </li>
        <li v-if="item.key === 'home'" class="p-nav-hide">
          <button ref="hideButton" type="button" class="p-nav-tile" aria-expanded="true" aria-controls="app-nav"
            :aria-label="t('app.hideNavigation')" @click="$emit('hide')">
            <svg class="flip-rtl" aria-hidden="true" viewBox="0 0 24 24"><path d="M4 4v16M21 12H9M15 6l-6 6 6 6" /></svg>
          </button>
        </li>
      </template>
    </ul>
    <div id="app-nav-menu" class="p-nav-menu">
      <LoadingSpinner v-if="catalogLoading" inline />
      <template v-if="open">
        <ul v-if="open.children!.length" :aria-label="t('preview.itemNavigation', { item: t(open.label) })">
          <NavItem v-for="item in open.children" :key="item.key" :item="item" />
        </ul>
        <p v-else-if="!catalogLoading">{{ t("nav.areaEmpty") }}</p>
      </template>
    </div>
  </nav>
</template>
