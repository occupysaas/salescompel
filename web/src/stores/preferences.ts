import { defineStore } from "pinia";
import { ref } from "vue";
import { language, languages, setLanguage } from "../i18n";
import {
  browserStorage,
  readPreference,
  writePreference,
} from "../preferences-core";
import { GROUPS_KEY, SIDEBAR_KEY, readCollapsed, readExpandedGroups } from "../app/sidebar";
export type Theme = "system" | "light" | "dark";
export const usePreferencesStore = defineStore("preferences", () => {
  const theme = ref<Theme>("light");
  const locale = language;
  const sidebarCollapsed = ref(false);
  const expandedGroups = ref<string[]>([]);
  function setSidebarCollapsed(value: boolean) {
    sidebarCollapsed.value = value;
    writePreference(browserStorage(), SIDEBAR_KEY, value ? "collapsed" : "");
  }
  function toggleGroup(key: string) {
    expandedGroups.value = expandedGroups.value.includes(key)
      ? expandedGroups.value.filter((k) => k !== key)
      : [...expandedGroups.value, key];
    writePreference(browserStorage(), GROUPS_KEY, JSON.stringify(expandedGroups.value));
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
    expandedGroups.value = readExpandedGroups(browserStorage());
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
  return { theme, locale, sidebarCollapsed, expandedGroups, setSidebarCollapsed, toggleGroup, setTheme, setLocale, initialize };
});
