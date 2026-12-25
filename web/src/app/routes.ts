import { previewDestination } from './navigation.ts';
import type { Component } from 'vue';
import type { RouteRecordRaw } from 'vue-router';
import type { RouteLike } from './modal-layers.ts';
const form: RouteLike['meta'] = { modal: 'standard', kind: 'form' };
const fullForm: RouteLike['meta'] = { modal: 'full', kind: 'form' };
export function appRoutes(components: Record<string, Component>): RouteRecordRaw[] {
  return [
    { path: '/preview/:pathMatch(.*)*', redirect: to => ({ path: previewDestination(to.path), query: to.query, hash: to.hash }) },
    { path: '/signed-out', component: components.signedOut ?? {} },
    { path: '/', component: components.frame ?? {}, children: [
      { path: '', component: components.home ?? {} },
      { path: 'analytics', component: components.analytics ?? {}, children: [
        { path: '', redirect: '/analytics/reports' },
        { path: 'reports', component: components.reports ?? {} },
        { path: 'reports/:id', component: components.report ?? {}, props: true },
        { path: 'dashboards', component: components.dashboards ?? {} },
        { path: 'dashboards/:id', component: components.dashboard ?? {}, props: true },
      ] },
      // Builders are full modals over the analytics lists, so they sit beside
      // the analytics page rather than inside its tabbed frame.
      { path: 'analytics/reports/new', component: components.reportBuilder ?? {}, meta: fullForm },
      { path: 'analytics/reports/:id/edit', component: components.reportBuilder ?? {}, props: true, meta: fullForm },
      { path: 'analytics/dashboards/new', component: components.dashboardEditor ?? {}, meta: fullForm },
      { path: 'analytics/dashboards/:id/edit', component: components.dashboardEditor ?? {}, props: true, meta: fullForm },
      { path: 'search', component: components.searchResults ?? {}, props: to => ({ q: typeof to.query.q === 'string' ? to.query.q : '', type: typeof to.query.type === 'string' ? to.query.type : '' }) },
      { path: 'o/:object', component: components.objectList ?? {}, props: true },
      { path: 'o/:object/new', component: components.recordForm ?? {}, props: true, meta: form },
      { path: 'r/:object/:id', component: components.recordPage ?? {}, props: true, meta: { modal: 'full', kind: 'detail' } },
      { path: 'r/Lead/:id/convert', component: components.leadConvert ?? {}, props: true, meta: fullForm },
      { path: 'r/:object/:id/edit', component: components.recordForm ?? {}, props: true, meta: form },
      { path: 'r/:object/:id/related/:relationship', component: components.relatedListPage ?? {}, props: true },
      { path: 'paused-flows', component: components.pausedFlows ?? {} },
      { path: 'list-emails', component: components.listEmails ?? {} },
      { path: 'list-emails/:id', component: components.listEmailDetail ?? {}, props: true, meta: { modal: 'full', kind: 'detail' } },
      { path: 'flow/:name', component: components.flowRun ?? {}, props: true, meta: form },
      { path: 'flow-run/:id', component: components.flowRun ?? {}, props: true, meta: form },
      { path: 'setup', component: components.setupHome ?? {} },
      { path: 'setup/objects/:object/validation-rules', component: components.validationRules ?? {}, props: true },
      { path: 'setup/objects/:object/validation-rules/new', component: components.validationRuleEditor ?? {}, props: true, meta: fullForm },
      { path: 'setup/objects/:object/validation-rules/:name/edit', component: components.validationRuleEditor ?? {}, props: true, meta: fullForm },
      { path: 'setup/objects/:object/formula-fields', component: components.formulaFields ?? {}, props: true },
      { path: 'setup/objects/:object/formula-fields/new', component: components.formulaFieldEditor ?? {}, props: true, meta: fullForm },
      { path: 'setup/objects/:object/formula-fields/:name/edit', component: components.formulaFieldEditor ?? {}, props: true, meta: fullForm },
      { path: 'setup/flows', component: components.flows ?? {} },
      { path: 'setup/flows/:name', component: components.flowDetail ?? {}, props: true, meta: { modal: 'full', kind: 'detail' } },
      { path: 'setup/flow-failures', component: components.flowFailures ?? {}, props: to => ({ flow: typeof to.query.flow === 'string' ? to.query.flow : '' }) },
      { path: 'setup/flow-failures/:id', component: components.flowFailureDetail ?? {}, props: true, meta: { modal: 'full', kind: 'detail' } },
      { path: 'setup/workflow-rules', component: components.workflowRules ?? {}, props: to => ({ object: typeof to.query.object === 'string' ? to.query.object : '' }) },
      { path: 'setup/assignment-rules', component: components.assignmentRules ?? {} },
      { path: 'setup/email-deliverability', component: components.emailDeliverability ?? {} },
      { path: 'setup/workflow-rules/:id', component: components.workflowRuleDetail ?? {}, props: true, meta: { modal: 'full', kind: 'detail' } },
      { path: 'setup/assignment-rules/:id', component: components.assignmentRuleDetail ?? {}, props: true, meta: { modal: 'full', kind: 'detail' } },
      { path: 'setup/territories', component: components.territories ?? {} },
      { path: 'setup/territories/:id', component: components.territoryDetail ?? {}, props: true, meta: { modal: 'full', kind: 'detail' } },
      { path: 'setup/named-credentials', component: components.namedCredentials ?? {} },
      { path: 'setup/named-credentials/new', component: components.namedCredentialEditor ?? {}, meta: fullForm },
      { path: 'setup/named-credentials/:name/edit', component: components.namedCredentialEditor ?? {}, props: true, meta: fullForm },
      { path: 'setup/external-credentials/new', component: components.externalCredentialEditor ?? {}, meta: fullForm },
      { path: 'setup/external-credentials/:name/edit', component: components.externalCredentialEditor ?? {}, props: true, meta: fullForm },
      { path: 'forecasts', component: components.forecasts ?? {} },
      { path: 'recycle-bin', component: components.recycleBin ?? {} },
      { path: 'unavailable', component: components.unavailable ?? {} },
      { path: ':pathMatch(.*)*', name: 'not-found', component: components.notFound ?? {} },
    ] },
  ];
}
