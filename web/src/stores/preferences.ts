import { defineStore } from "pinia";
import { ref } from "vue";
import { language, languages, setLanguage } from "../i18n";
import {
  browserStorage,
  readPreference,
  writePreference,
} from "../preferences-core";
import { GROUPS_KEY, SIDEBAR_KEY, readCollapsed, readCollapsedGroups } from "../app/sidebar";
export type Theme = "system" | "light" | "dark";
export const usePreferencesStore = defineStore("preferences", () => {
  const theme = ref<Theme>("light");
  const locale = language;
  const sidebarCollapsed = ref(false);
  const collapsedGroups = ref<string[]>([]);
  function setSidebarCollapsed(value: boolean) {
    sidebarCollapsed.value = value;
    writePreference(browserStorage(), SIDEBAR_KEY, value ? "collapsed" : "");
  }
  function toggleGroup(key: string) {
    collapsedGroups.value = collapsedGroups.value.includes(key)
      ? collapsedGroups.value.filter((k) => k !== key)
      : [...collapsedGroups.value, key];
    writePreference(browserStorage(), GROUPS_KEY, JSON.stringify(collapsedGroups.value));
  }
  function setTheme(value: Theme) {
    theme.value = value;
    document.documentElement.dataset.theme = value;
    writePreference(browserStorage(), "salescompel.theme", value);
  }
  async function setLocale(code: string) {
    await setLanguage(code);
    writePreference(browserStorage(), "salescompel.locale", locale.value);
  }
  async function initialize() {
    sidebarCollapsed.value = readCollapsed(browserStorage());
    collapsedGroups.value = readCollapsedGroups(browserStorage());
    setTheme(
      readPreference(
        browserStorage(),
        "salescompel.theme",
        ["system", "light", "dark"],
        "light",
      ) as Theme,
    );
    await setLanguage(
      readPreference(
        browserStorage(),
        "salescompel.locale",
        languages.map((l) => l.code),
        "en_US",
      ),
    );
  }
  return { theme, locale, sidebarCollapsed, collapsedGroups, setSidebarCollapsed, toggleGroup, setTheme, setLocale, initialize };
});
