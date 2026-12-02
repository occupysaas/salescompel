<script setup lang="ts">
import { ref, useId, computed } from "vue";
import { useI18n } from "vue-i18n";
import { useRoute } from "vue-router";
import type { NavItem } from "./navigation";
const props = defineProps<{ item: NavItem }>();
const route = useRoute();
const current = computed(() => props.item.currentEligible !== false && props.item.path === route.path && /^\/o\/[^/]+$/.test(route.path));
const label = computed(() => props.item.literalLabel ? props.item.label : t(props.item.label));
const { t } = useI18n({ useScope: "global" });
const expanded = ref(false);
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
        :class="{ 'p-nav-group': !item.path && !item.object }"
        :aria-label="t('preview.itemNavigation', { item: label })"
        :aria-expanded="expanded"
        :aria-controls="submenuId"
        @click="expanded = !expanded"
      >
        <span v-if="!item.path && !item.object">{{ label }}</span
        ><span
          class="p-chevron flip-rtl"
          :class="{ 'p-expanded': expanded }"
          aria-hidden="true"
          >›</span
        >
      </button>
    </div>
    <ul
      v-if="item.children"
      v-show="expanded"
      :id="submenuId"
      role="group"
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
