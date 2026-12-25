import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue';
import { t, language, languages } from '../i18n';
import { bootstrap } from '../session.ts';
import { onModalClosed } from '../app/route-modal.ts';
import { usePreferencesStore } from '../stores/preferences.ts';
import { todayIn, type HomeContext, type Queries } from './home-queries.ts';
import { HomeState, type Sources } from './home-state.ts';
import { rowsOf, type Point } from './home-shape.ts';
import { count, money, monthName, shortDate, weekName } from './home-format.ts';

/** Loads a home page when it opens, with Refresh, for another scope and after a record opened over it closes. */
export function useHome(build: (context: HomeContext) => Queries, given?: HomeState, sources: Sources = {}) {
  const state = reactive(given ?? new HomeState()) as HomeState;
  const preferences = usePreferencesStore();
  const today = ref(todayIn('', new Date()));
  /** Counts the reloads, for a card that loads its own data. */
  const reloads = ref(0);
  let left = false;
  async function load(keep: boolean) {
    const user = await bootstrap().catch(() => null);
    if (left || !user) return; // Without a session the app goes to its sign-in page.
    today.value = todayIn(user.timeZone, new Date());
    await state.load(build({ userId: user.id, scope: preferences.homeScope, today: today.value }), sources, keep);
  }
  onMounted(() => { void load(false); });
  watch(() => preferences.homeScope, () => { void load(false); });
  const refresh = () => { reloads.value++; return load(true); };
  onModalClosed(() => { void refresh(); });
  onBeforeUnmount(() => { left = true; state.cancel(); });

  const locale = computed(() => languages.find(l => l.code === language.value)?.bcp47 ?? 'en-US');
  const currency = computed((): string | undefined => rowsOf(state.cards.currency)[0]?.DefaultCurrencyIsoCode ?? undefined);
  const format = {
    money: (value: number, of = currency.value) => money(value, of, locale.value),
    shortMoney: (value: number) => money(value, currency.value, locale.value, true),
    count: (value: number) => count(value, locale.value),
    date: (value: string) => shortDate(value, locale.value),
    month: (point: Point) => monthName(point.label, locale.value),
    week: (point: Point) => weekName(point.label, locale.value),
    /** A bar's own name, or the word for the leads without a source and for the rest. */
    name: (point: Point) => point.kind ? t(`home.${point.kind}`) : point.label,
    deals: (value: number) => value ? t('home.deals', { count: count(value, locale.value) }) : t('home.noDeals'),
  };
  return { state, today, locale, format, reloads, refresh };
}
/** What a card gets from its page. */
export type Home = ReturnType<typeof useHome>;
