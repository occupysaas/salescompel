<script setup lang="ts">
import { ref, useId, computed } from "vue";
import { useI18n } from "vue-i18n";
import { isCurrentNavigation, type NavItem } from "./navigation";
import { pageRoute } from "./route-modal";
import { containsCurrent, groupOpen } from "./sidebar";
import { usePreferencesStore } from "../stores/preferences";
const props = withDefaults(defineProps<{ item: NavItem; level?: number }>(), { level: 0 });
const { t } = useI18n({ useScope: "global" });
const preferences = usePreferencesStore();
const current = computed(() => isCurrentNavigation(props.item, pageRoute.value.path));
const topGroup = computed(() => props.level === 0 && !!props.item.children && !props.item.path && !props.item.object);
const label = computed(() => props.item.literalLabel ? props.item.label : t(props.item.label));
const expanded = ref(false);
const open = computed(() => topGroup.value
  ? groupOpen(props.item.key, preferences.collapsedGroups, containsCurrent(props.item, pageRoute.value.path))
  : expanded.value);
const submenuId = `app-submenu-${useId()}`;
</script>
<template>
  <li>
    <div class="p-nav-row">
      <RouterLink custom v-slot="{ href, navigate }" v-if="item.state === 'live' && item.path" :to="item.path"><a :href="href" :aria-current="current ? 'page' : undefined" @click="navigate">{{
        label
      }}</a></RouterLink>
      <button v-else-if="item.object || !item.children" class="p-nav-planned" aria-disabled="true" disabled>
        <span>{{ label }}</span
        ><span class="p-planned-tag">{{ t("preview.planned") }}</span>
      </button>
      <button
        v-if="item.children"
        class="p-nav-expand"
        :class="{ 'p-nav-group': !item.path && !item.object, 'p-nav-top': topGroup }"
        :aria-label="t('preview.itemNavigation', { item: label })"
        :aria-expanded="open"
        :aria-controls="submenuId"
        @click="topGroup ? preferences.toggleGroup(item.key) : (expanded = !expanded)"
      >
        <span v-if="!item.path && !item.object">{{ label }}</span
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
        :level="level + 1"
      />
    </ul>
  </li>
</template>
