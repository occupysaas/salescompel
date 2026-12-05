import { previewDestination } from './navigation.ts';
import type { Component } from 'vue';
import type { RouteRecordRaw } from 'vue-router';
export function appRoutes(components: Record<string, Component>): RouteRecordRaw[] {
  return [
    { path: '/preview/:pathMatch(.*)*', redirect: to => ({ path: previewDestination(to.path), query: to.query, hash: to.hash }) },
    { path: '/signed-out', component: components.signedOut ?? {} },
    { path: '/', component: components.frame ?? {}, children: [
      { path: '', component: components.home ?? {} },
      { path: 'analytics', component: components.analytics ?? {}, children: [
        { path: '', redirect: '/analytics/reports' },
        { path: 'reports', component: components.reports ?? {} },
        { path: 'reports/new', component: components.reportBuilder ?? {} },
        { path: 'reports/:id/edit', component: components.reportBuilder ?? {}, props: true },
        { path: 'reports/:id', component: components.report ?? {}, props: true },
        { path: 'dashboards', component: components.dashboards ?? {} },
        { path: 'dashboards/new', component: components.dashboardEditor ?? {} },
        { path: 'dashboards/:id/edit', component: components.dashboardEditor ?? {}, props: true },
        { path: 'dashboards/:id', component: components.dashboard ?? {}, props: true },
      ] },
      { path: 'search', component: components.searchResults ?? {}, props: to => ({ q: typeof to.query.q === 'string' ? to.query.q : '' }) },
      { path: 'o/:object', component: components.objectList ?? {}, props: true },
      { path: 'o/:object/new', component: components.recordForm ?? {}, props: true },
      { path: 'r/:object/:id', component: components.recordPage ?? {}, props: true },
      { path: 'r/Lead/:id/convert', component: components.leadConvert ?? {}, props: true },
      { path: 'r/:object/:id/edit', component: components.recordForm ?? {}, props: true },
      { path: 'r/:object/:id/related/:relationship', component: components.relatedListPage ?? {}, props: true },
      { path: 'unavailable', component: components.unavailable ?? {} },
      { path: ':pathMatch(.*)*', name: 'not-found', component: components.notFound ?? {} },
    ] },
  ];
}
