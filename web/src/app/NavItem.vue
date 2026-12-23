<script setup lang="ts">
import { useId, computed } from "vue";
import { useI18n } from "vue-i18n";
import { isCurrentNavigation, type NavItem } from "./navigation";
import { pageRoute } from "./route-modal";
import { containsCurrent, groupOpen } from "./sidebar";
import { usePreferencesStore } from "../stores/preferences";
const props = defineProps<{ item: NavItem }>();
const { t } = useI18n({ useScope: "global" });
const preferences = usePreferencesStore();
const current = computed(() => isCurrentNavigation(props.item, pageRoute.value.path));
const label = computed(() => props.item.literalLabel ? props.item.label : t(props.item.label));
const open = computed(() => groupOpen(props.item.key, preferences.expandedGroups, containsCurrent(props.item, pageRoute.value.path)));
const submenuId = `app-submenu-${useId()}`;
</script>
<template>
  <li>
    <div class="p-nav-row">
      <RouterLink custom v-slot="{ href, navigate }" v-if="item.path" :to="item.path"><a :href="href" :aria-current="current ? 'page' : undefined" @click="navigate">{{
        label
      }}</a></RouterLink>
      <button
        v-else
        class="p-nav-group p-nav-top"
        :aria-label="t('preview.itemNavigation', { item: label })"
        :aria-expanded="open"
        :aria-controls="submenuId"
        @click="preferences.toggleGroup(item.key)"
      >
        <span>{{ label }}</span
        ><span
          class="p-chevron flip-rtl"
          :class="{ 'p-expanded': open }"
          aria-hidden="true"
          >›</span
        >
      </button>
    </div>
    <ul
      v-if="item.children"
      v-show="open"
      :id="submenuId"
      :aria-label="label"
      class="p-nav-children"
    >
      <NavItem
        v-for="child in item.children"
        :key="child.key"
        :item="child"
      />
    </ul>
  </li>
</template>
