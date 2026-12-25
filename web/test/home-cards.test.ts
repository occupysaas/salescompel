import test from 'node:test';
import assert from 'node:assert/strict';
import { h } from 'vue';
import { renderer } from './home-render.ts';

test('a card shows its own state', async () => {
  const r = await renderer();
  try {
    const card = (props: object) => r.render('/src/home/HomeCard.vue', { title: 'Open pipeline', ...props }, () => h('p', 'content'));
    let html = await card({ result: { state: 'hidden' } });
    assert.doesNotMatch(html, /<[a-z]/);
    html = await card({ result: undefined });
    assert.match(html, /aria-busy="true"/); assert.match(html, /Loading…/); assert.doesNotMatch(html, /content/);
    html = await card({ result: { state: 'error', code: 'SERVER_UNAVAILABLE' } });
    assert.match(html, /role="alert"/); assert.match(html, /Try again/); assert.doesNotMatch(html, /content/);
    html = await card({ result: { state: 'ok', rows: [] }, to: '/o/Opportunity' });
    assert.match(html, /<h2[^>]*><a href="\/o\/Opportunity"[^>]*>Open pipeline<\/a>/); assert.match(html, /content/); assert.match(html, /aria-busy="false"/);
    html = await card({ result: { state: 'ok', rows: [] } });
    assert.doesNotMatch(html, /<a /);
  } finally { await r.close(); }
});
test('a figure shows its value and what it covers', async () => {
  const r = await renderer();
  try {
    const html = await r.render('/src/home/HomeFigure.vue', { title: 'Won this month', result: { state: 'ok', rows: [] }, value: '$0', note: 'No deals' });
    assert.match(html, /\$0/); assert.match(html, /No deals/);
  } finally { await r.close(); }
});
test('a list shows five rows and offers the rest', async () => {
  const r = await renderer();
  try {
    const { default: List } = await r.load('/src/home/HomeList.vue');
    assert.ok(List);
    const rows = (n: number) => Array.from({ length: n }, (_, i) => ({ Id: `row${i}` }));
    const list = (n: number) => r.render('/src/home/HomeList.vue', { rows: rows(n), empty: 'No tasks are due.', more: '/o/Task' }, (({ row }: any) => h('i', row.Id)) as any);
    let html = await list(6);
    assert.equal(html.match(/<li/g)?.length, 5); assert.match(html, /href="\/o\/Task"[^>]*>Show all/);
    html = await list(5); assert.equal(html.match(/<li/g)?.length, 5); assert.doesNotMatch(html, /Show all/);
    html = await list(0); assert.match(html, /No tasks are due\./); assert.doesNotMatch(html, /<ul/);
  } finally { await r.close(); }
});
test('Mine and All are a labeled choice, kept in the browser', async () => {
  const r = await renderer();
  const kept = new Map<string, string>();
  (globalThis as any).window = { localStorage: { getItem: (k: string) => kept.get(k) ?? null, setItem: (k: string, v: string) => { kept.set(k, v); } } };
  try {
    const html = await r.render('/src/home/ScopeSwitch.vue');
    assert.match(html, /role="group"[^>]*aria-label="Whose records"/);
    assert.match(html, /aria-pressed="true"[^>]*>Mine/); assert.match(html, /aria-pressed="false"[^>]*>All/);
    const { usePreferencesStore } = await r.load('/src/stores/preferences.ts');
    const { createPinia } = await import('pinia');
    const store = usePreferencesStore(createPinia());
    assert.equal(store.homeScope, 'mine');
    store.setHomeScope('all'); assert.equal(kept.get('salescompel.homeScope'), 'all');
    assert.equal(usePreferencesStore(createPinia()).homeScope, 'all', 'the next visit starts with it');
  } finally { delete (globalThis as any).window; await r.close(); }
});
