<script setup lang="ts">
// A header button with a menu under it. The slot holds the menu's items: buttons with a menuitem role.
import { nextTick, onBeforeUnmount, onMounted, ref } from "vue";
defineProps<{ label: string; heading?: string; detail?: string }>();
const open = ref(false),
  root = ref<HTMLElement>(),
  button = ref<HTMLButtonElement>(),
  menu = ref<HTMLElement>();
const items = () => Array.from(menu.value?.querySelectorAll<HTMLElement>("[role^=menuitem]") ?? []);
async function show(last = false) {
  open.value = true;
  await nextTick();
  const all = items();
  (last ? all.at(-1) : all.find((i) => i.ariaChecked === "true") ?? all[0])?.focus();
}
function hide() {
  open.value = false;
  button.value?.focus();
}
function key(event: KeyboardEvent) {
  if (!open.value) {
    if (event.key !== "ArrowDown" && event.key !== "ArrowUp") return;
    event.preventDefault();
    void show(event.key === "ArrowUp");
    return;
  }
  // Tab leaves from the button, so it goes on to the next control of the header.
  if (event.key === "Tab") return hide();
  if (event.key === "Escape") { event.stopPropagation(); return hide(); }
  const all = items(), at = all.indexOf(document.activeElement as HTMLElement);
  const next = { ArrowDown: at + 1, ArrowUp: at < 0 ? -1 : at - 1, Home: 0, End: -1 }[event.key];
  if (next === undefined) return;
  event.preventDefault();
  all.at(next % all.length)?.focus();
}
function outside(event: Event) {
  if (!root.value?.contains(event.target as Node)) open.value = false;
}
onMounted(() => document.addEventListener("pointerdown", outside));
onBeforeUnmount(() => document.removeEventListener("pointerdown", outside));
</script>
<template>
  <div ref="root" class="header-menu" @keydown="key">
    <button ref="button" type="button" class="header-control" aria-haspopup="menu" :aria-expanded="open" :aria-label="label"
      @click="open ? hide() : show()"><slot name="button" /></button>
    <div v-if="open" class="header-popup">
      <p v-if="heading"><strong>{{ heading }}</strong><span v-if="detail">{{ detail }}</span></p>
      <div ref="menu" role="menu" :aria-label="label" @click="hide"><slot /></div>
    </div>
  </div>
</template>
<style scoped>
.header-menu { position: relative; flex: none; }
.header-popup { position: absolute; inset-block-start: calc(100% + 8px); inset-inline-end: 0; z-index: 20; min-inline-size: 13rem; max-inline-size: calc(100vw - 32px); padding-block: 6px; background: var(--p-bg); color: var(--p-ink); border: 1px solid var(--p-rule); }
.header-popup p { margin: 0; padding: 8px 14px 10px; font-size: 13px; border-block-end: 1px solid var(--p-hair); overflow-wrap: anywhere; }
.header-popup p > * { display: block; }
.header-popup p span { color: var(--p-muted); }
</style>
