import { createRouter, createWebHashHistory } from "vue-router";
import { nextTick } from "vue";
import AppFrame from "./app/AppFrame.vue";
import Home from "./app/Home.vue";
import SignedOut from "./app/SignedOut.vue";
import AppNotFound from "./app/NotFound.vue";
import Unavailable from "./app/Unavailable.vue";
import ObjectList from "./records/ObjectList.vue";
import RecordPage from "./records/RecordPage.vue";
import RelatedListPage from "./records/RelatedListPage.vue";
import LiveRecordForm from "./records/RecordForm.vue";
import Placeholder from "./records/Placeholder.vue";
import { appRoutes } from "./app/routes";
import { sessionLanguage, sessionEndedRedirect } from "./app/routing";
import { createSessionGuard, updatePage } from "./app/route-guard";
import { loadObjects } from "./app/catalog";
import { bootstrap, onSessionEnded } from "./session";
import { language, setLanguage } from "./i18n";
import PreviewLayout from "./preview/PreviewLayout.vue";
import RecordList from "./preview/RecordList.vue";
import RecordDetail from "./preview/RecordDetail.vue";
import RecordForm from "./preview/RecordForm.vue";
import EvidencePage from "./preview/EvidencePage.vue";
import NotFound from "./preview/NotFound.vue";
const objectRoutes = (["accounts", "contacts"] as const).flatMap((object) => [
  { path: object, component: RecordList, props: { object } },
  { path: `${object}/new`, component: RecordForm, props: { object } },
  { path: `${object}/:id/edit`, component: RecordForm, props: { object } },
  { path: `${object}/:id`, component: RecordDetail, props: { object } },
]);
export const router = createRouter({
  history: createWebHashHistory(),
  routes: [
    ...appRoutes({ frame: AppFrame, home: Home, signedOut: SignedOut,
      objectList: ObjectList, recordPage: RecordPage, recordForm: LiveRecordForm, relatedListPage: RelatedListPage, placeholder: Placeholder, notFound: AppNotFound, unavailable: Unavailable }),
    {
      path: "/preview",
      component: PreviewLayout,
      children: [
        { path: "", redirect: "/preview/accounts" },
        ...objectRoutes,
        { path: "evidence", component: EvidencePage },
        { path: ":pathMatch(.*)*", component: NotFound },
      ],
    },
  ],
  scrollBehavior: () => ({ top: 0 }),
});

const guard = createSessionGuard({
  bootstrap, loadObjects,
  applyLanguage: user => setLanguage(sessionLanguage(user.language, language.value)),
});
router.beforeEach(guard.beforeEach);
onSessionEnded(reason => {
  guard.reset();
  const target = sessionEndedRedirect(router.currentRoute.value, reason);
  if (target) void router.replace(target);
});
router.afterEach(async (_to, _from, failure) => {
  if (failure) return;
  await nextTick();
  updatePage();
});
