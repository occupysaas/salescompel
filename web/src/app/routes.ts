import { previewDestination } from './navigation.ts';
import type { Component } from 'vue';
import type { RouteRecordRaw } from 'vue-router';
export function appRoutes(components: Record<string, Component>): RouteRecordRaw[] {
  const placeholder = components.placeholder ?? {};
  return [
    { path: '/preview/:pathMatch(.*)*', redirect: to => ({ path: previewDestination(to.path), query: to.query, hash: to.hash }) },
    { path: '/signed-out', component: components.signedOut ?? {} },
    { path: '/', component: components.frame ?? {}, children: [
      { path: '', component: components.home ?? {} },
      { path: 'o/:object', component: components.objectList ?? placeholder, props: true },
      { path: 'o/:object/new', component: components.recordForm ?? placeholder, props: true },
      { path: 'r/:object/:id', component: components.recordPage ?? placeholder, props: true },
      { path: 'r/:object/:id/edit', component: components.recordForm ?? placeholder, props: true },
      { path: 'r/:object/:id/related/:relationship', component: components.relatedListPage ?? placeholder, props: true },
      { path: 'unavailable', component: components.unavailable ?? {} },
      { path: ':pathMatch(.*)*', name: 'not-found', component: components.notFound ?? {} },
    ] },
  ];
}
