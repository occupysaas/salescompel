<script setup lang="ts">
import { computed, useId } from "vue";
import { useI18n } from "vue-i18n";
import { isCurrentNavigation, type NavItem } from "./navigation";
import { pageRoute } from "./route-modal";
const props = defineProps<{ item: NavItem }>();
const { t } = useI18n({ useScope: "global" });
const current = computed(() => isCurrentNavigation(props.item, pageRoute.value.path));
const label = computed(() => props.item.literalLabel ? props.item.label : t(props.item.label));
const labelId = `app-group-${useId()}`;
</script>
<template>
  <li>
    <RouterLink v-if="item.path" custom v-slot="{ href, navigate }" :to="item.path"><a :href="href" :aria-current="current ? 'page' : undefined" @click="navigate">{{
      label
    }}</a></RouterLink>
    <template v-else>
      <span :id="labelId" class="p-nav-heading">{{ label }}</span>
      <ul :aria-labelledby="labelId">
        <NavItem v-for="child in item.children" :key="child.key" :item="child" />
      </ul>
    </template>
  </li>
</template>
