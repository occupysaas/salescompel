import PausedFlows from './flows/PausedFlows.vue';
import FlowRun from './flows/FlowRun.vue';
import LeadConvert from './records/LeadConvert.vue';
import DashboardView from './analytics/DashboardView.vue';
import DashboardEditor from './analytics/DashboardEditor.vue';
import ReportList from './analytics/ReportList.vue';
import DashboardList from './analytics/DashboardList.vue';
import ReportBuilder from './analytics/ReportBuilder.vue';
import ReportView from './analytics/ReportView.vue';
import { createRouter, createWebHashHistory } from "vue-router";
import { nextTick } from "vue";
import AppFrame from "./app/AppFrame.vue";
import SearchResults from "./search/SearchResults.vue";
import Home from "./app/Home.vue";
import SalesHome from "./home/SalesHome.vue";
import ServiceHome from "./home/ServiceHome.vue";
import MarketingHome from "./home/MarketingHome.vue";
import SettingsHome from "./home/SettingsHome.vue";
import SignedOut from "./app/SignedOut.vue";
import AppNotFound from "./app/NotFound.vue";
import Unavailable from "./app/Unavailable.vue";
import RecycleBin from "./records/RecycleBin.vue";
import SetupHome from "./setup/SetupHome.vue";
import ValidationRules from "./setup/ValidationRules.vue";
import ValidationRuleEditor from "./setup/ValidationRuleEditor.vue";
import FormulaFields from "./setup/FormulaFields.vue";
import FormulaFieldEditor from "./setup/FormulaFieldEditor.vue";
import Flows from "./setup/Flows.vue";
import FlowDetail from "./setup/FlowDetail.vue";
import FlowFailures from "./setup/FlowFailures.vue";
import FlowFailureDetail from "./setup/FlowFailureDetail.vue";
import WorkflowRules from "./setup/WorkflowRules.vue";
import AssignmentRules from "./setup/AssignmentRules.vue";
import WorkflowRuleDetail from "./setup/WorkflowRuleDetail.vue";
import OutboundMessages from "./setup/OutboundMessages.vue";
import OutboundMessageDetail from "./setup/OutboundMessageDetail.vue";
import AssignmentRuleDetail from "./setup/AssignmentRuleDetail.vue";
import Territories from "./setup/Territories.vue";
import TerritoryDetail from "./setup/TerritoryDetail.vue";
import NamedCredentials from "./setup/NamedCredentials.vue";
import NamedCredentialEditor from "./setup/NamedCredentialEditor.vue";
import ExternalCredentialEditor from "./setup/ExternalCredentialEditor.vue";
import ExternalServices from "./setup/ExternalServices.vue";
import ExternalServiceDetail from "./setup/ExternalServiceDetail.vue";
import ExternalServiceEditor from "./setup/ExternalServiceEditor.vue";
import HttpCalloutEditor from "./setup/HttpCalloutEditor.vue";
import Forecasts from "./forecasts/Forecasts.vue";
import EmailDeliverability from "./setup/EmailDeliverability.vue";
import ObjectList from "./records/ObjectList.vue";
import ListEmails from "./records/ListEmails.vue";
import ListEmailDetail from "./records/ListEmailDetail.vue";
import RecordPage from "./records/RecordPage.vue";
import RelatedListPage from "./records/RelatedListPage.vue";
import LiveRecordForm from "./records/RecordForm.vue";
import { appRoutes } from "./app/routes";
import { sessionLanguage } from "./app/routing";
import { createSessionGuard, updatePage } from "./app/route-guard";
import { installRouteModals, keepsFocus, keepsScroll } from "./app/route-modal";
import { loadObjects } from "./app/catalog";
import { bootstrap, onSessionEnded } from "./session";
import { languages, setLanguage } from "./i18n";
import { browserStorage, readPreference } from "./preferences-core";
export const router = createRouter({
  history: createWebHashHistory(),
  routes: [
    ...appRoutes({ flowRun: FlowRun, pausedFlows: PausedFlows, reports: ReportList, dashboards: DashboardList, dashboard: DashboardView, dashboardEditor: DashboardEditor, report: ReportView, reportBuilder: ReportBuilder, frame: AppFrame, home: Home, salesHome: SalesHome, serviceHome: ServiceHome, marketingHome: MarketingHome, settingsHome: SettingsHome, searchResults: SearchResults, signedOut: SignedOut,
      leadConvert: LeadConvert, objectList: ObjectList, recordPage: RecordPage, forecasts: Forecasts, recordForm: LiveRecordForm, relatedListPage: RelatedListPage, recycleBin: RecycleBin, setupHome: SetupHome, validationRules: ValidationRules, validationRuleEditor: ValidationRuleEditor, formulaFields: FormulaFields, formulaFieldEditor: FormulaFieldEditor, flows: Flows, flowDetail: FlowDetail, flowFailures: FlowFailures, flowFailureDetail: FlowFailureDetail, workflowRules: WorkflowRules, workflowRuleDetail: WorkflowRuleDetail, outboundMessages: OutboundMessages, outboundMessageDetail: OutboundMessageDetail, assignmentRules: AssignmentRules, assignmentRuleDetail: AssignmentRuleDetail, territories: Territories, territoryDetail: TerritoryDetail, namedCredentials: NamedCredentials, namedCredentialEditor: NamedCredentialEditor, externalCredentialEditor: ExternalCredentialEditor, externalServices: ExternalServices, externalServiceDetail: ExternalServiceDetail, externalServiceEditor: ExternalServiceEditor, httpCalloutEditor: HttpCalloutEditor, emailDeliverability: EmailDeliverability, listEmails: ListEmails, listEmailDetail: ListEmailDetail, notFound: AppNotFound, unavailable: Unavailable }),
  ],
  // Opening or closing a modal keeps the page's scroll position.
  scrollBehavior: (to, from) => keepsScroll(to, from) ? false : { top: 0 },
});
installRouteModals(router);

const guard = createSessionGuard({
  bootstrap, loadObjects,
  applyLanguage: user => setLanguage(sessionLanguage(user.language, readPreference(browserStorage(), 'salescompel.locale', languages.map(l => l.code), ''))),
});
router.beforeEach(guard.beforeEach);
onSessionEnded(reason => {
  guard.reset();
  const target = guard.sessionEndedRedirect(router.currentRoute.value, reason);
  if (target) void router.replace(target);
});
router.afterEach(async (to, from, failure) => {
  if (failure) return;
  const keepFocus = keepsFocus(to, from);
  await nextTick();
  updatePage(document, keepFocus);
});
