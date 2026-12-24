<script setup lang="ts">
// The right end of the header: documentation, language, and the user's own menu with the theme and signing out.
import { ref } from "vue";
import { t, languages } from "../i18n";
import { bootstrap, type SessionUser } from "../session";
import { usePreferencesStore, type Theme } from "../stores/preferences";
import { docsURL } from "./links";
import HeaderMenu from "./HeaderMenu.vue";
const emit = defineEmits<{ signOut: []; error: [key: string] }>();
const preferences = usePreferencesStore();
const user = ref<SessionUser | null>(null);
// The session is already loaded here, so this only reads it.
void bootstrap().then((value) => { user.value = value; }).catch(() => {});
const themes: Theme[] = ["system", "light", "dark"];
const names: Record<string, string> = {
  en_US: "English",
  fr: "Français",
  de: "Deutsch",
  pt_BR: "Português (Brasil)",
  iw: "עברית",
};
const tags: Record<string, string> = { en_US: "en-US", pt_BR: "pt-BR", iw: "he" };
async function chooseLocale(code: string) {
  try {
    await preferences.setLocale(code);
    emit("error", "");
  } catch {
    emit("error", "preview.languageError");
  }
}
</script>
<template>
  <div class="p-header-controls">
    <a class="header-docs" :href="docsURL" target="_blank" rel="noopener noreferrer">{{ t("nav.docs") }}</a>
    <HeaderMenu class="p-language" :label="t('language.label')">
      <template #button>
        <svg aria-hidden="true" viewBox="0 0 24 24"><circle cx="12" cy="12" r="9.5" /><ellipse cx="12" cy="12" rx="4" ry="9.5" /><path d="M3.8 8.5h16.4M3.8 15.5h16.4" /></svg>
      </template>
      <button v-for="lang in languages" :key="lang.code" type="button" role="menuitemradio" tabindex="-1" :lang="tags[lang.code] ?? lang.code"
        :data-value="lang.code" :aria-checked="preferences.locale === lang.code" @click="chooseLocale(lang.code)">{{ names[lang.code] ?? lang.code }}</button>
    </HeaderMenu>
    <HeaderMenu class="p-user" :label="user?.name ? `${t('app.userMenu')}: ${user.name}` : t('app.userMenu')" :heading="user?.name" :detail="user?.username">
      <template #button>
        <svg aria-hidden="true" viewBox="0 0 24 24"><circle cx="12" cy="8" r="4" /><path d="M4 21c0-4.4 3.6-7 8-7s8 2.6 8 7" /></svg>
        <span v-if="user?.name" class="p-user-name">{{ user.name }}</span>
        <span aria-hidden="true">▾</span>
      </template>
      <div role="group" :aria-label="t('preview.theme')">
        <span class="p-menu-heading" aria-hidden="true">{{ t("preview.theme") }}</span>
        <button v-for="theme in themes" :key="theme" type="button" role="menuitemradio" tabindex="-1" :data-value="theme"
          :aria-checked="preferences.theme === theme" @click="preferences.setTheme(theme)">{{ t(`preview.${theme}`) }}</button>
      </div>
      <button type="button" role="menuitem" tabindex="-1" class="p-sign-out" @click="$emit('signOut')">{{ t("app.signOut") }}</button>
    </HeaderMenu>
  </div>
</template>
<style>
.p-header-controls { display: flex; align-items: center; gap: 12px; margin-inline-start: auto; }
.preview-app .header-docs { color: #fff; font-size: 14px; text-decoration: none; }
.preview-app .header-docs:hover { color: #fff; text-decoration: underline; }
.preview-app .p-header .header-control { display: flex; align-items: center; gap: 8px; min-block-size: 38px; padding: 6px 9px; background: transparent; color: #fff; border: 1px solid #777; font-size: 14px; font-weight: 400; }
.preview-app .p-header .header-control:hover, .preview-app .p-header .header-control[aria-expanded="true"] { background: #333; border-color: #fff; }
.header-control svg { inline-size: 20px; block-size: 20px; flex: none; fill: none; stroke: currentColor; stroke-width: 1.6; stroke-linecap: round; }
.p-user-name { max-inline-size: 10rem; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.preview-app .p-header-controls [role^="menuitem"] { display: block; inline-size: 100%; padding: 8px 14px; border: 0; font-size: 14px; font-weight: 400; text-align: start; }
.preview-app .p-header-controls [role^="menuitem"]:focus-visible { outline-offset: -3px; }
.preview-app .p-header-controls [aria-checked="true"] { background: var(--p-selected); color: var(--p-selected-text); font-weight: 700; box-shadow: inset 4px 0 0 var(--p-selected-rule); }
[dir="rtl"] .preview-app .p-header-controls [aria-checked="true"], .preview-app[dir="rtl"] .p-header-controls [aria-checked="true"] { box-shadow: inset -4px 0 0 var(--p-selected-rule); }
.p-menu-heading { display: block; padding: 8px 14px 4px; font-size: 12px; color: var(--p-muted); }
.preview-app .p-header-controls .p-sign-out { margin-block-start: 6px; border-block-start: 1px solid var(--p-hair); }
/* A small screen has the Docs link in the drawer and the user's name in the menu. */
@media (max-width: 720px) { .p-header-controls { gap: 8px; } .p-header .header-docs, .p-user-name { display: none; } }
</style>
