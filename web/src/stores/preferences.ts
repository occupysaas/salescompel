import { defineStore } from "pinia";
import { ref, watch } from "vue";
import { language, languages, setLanguage } from "../i18n";
import {
  browserStorage,
  readPreference,
  writePreference,
} from "../preferences-core";
import { AREA_KEY, SIDEBAR_KEY, readArea, readCollapsed } from "../app/sidebar";
import type { Scope } from "../home/home-queries";
export type Theme = "system" | "light" | "dark";
export const usePreferencesStore = defineStore("preferences", () => {
  const theme = ref<Theme>("light");
  const locale = language;
  const sidebarCollapsed = ref(false);
  const navArea = ref("");
  const homeScope = ref(readPreference(browserStorage(), "salescompel.homeScope", ["mine", "all"], "mine") as Scope);
  function setHomeScope(value: Scope) {
    homeScope.value = value;
    writePreference(browserStorage(), "salescompel.homeScope", value);
  }
  watch(navArea, (value) => writePreference(browserStorage(), AREA_KEY, value));
  function setSidebarCollapsed(value: boolean) {
    sidebarCollapsed.value = value;
    writePreference(browserStorage(), SIDEBAR_KEY, value ? "collapsed" : "");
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
    navArea.value = readArea(browserStorage());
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
  return { theme, locale, sidebarCollapsed, navArea, homeScope, setHomeScope, setSidebarCollapsed, setTheme, setLocale, initialize };
});
