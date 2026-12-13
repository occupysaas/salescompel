import test from 'node:test';
import assert from 'node:assert/strict';
import { loadMore } from '../src/app/load-more-focus.ts';

// A tiny stand-in for the list: items, each with an optional link, plus the button and an alert's Retry.
class El {
  tabIndex = 0; name: string; children: El[];
  constructor(name: string, children: El[] = []) { this.name = name; this.children = children; }
  focus() { focused = this; }
  querySelector(sel: string): El | null { return this.querySelectorAll(sel)[0] ?? null; }
  querySelectorAll(sel: string): El[] {
    const all: El[] = []; const walk = (e: El) => { for (const c of e.children) { if (matches(c, sel)) all.push(c); walk(c); } }; walk(this); return all;
  }
}
const matches = (e: El, sel: string) => sel.split(',').some(s => e.name === s.trim().replace(/:not\(\[disabled\]\)/g, ''));
let focused: El | null = null;
const body = new El('body');
(globalThis as any).document = { body, get activeElement() { return focused ?? body; } };
const row = (link: boolean) => new El('tbody tr', link ? [new El('a[href]')] : []);

test('after Load more, focus goes to the first new row\'s link, else the row, else the button, else Retry', async () => {
  const root = new El('root', [row(true)]);
  focused = null;
  await loadMore(root as never, { items: 'tbody tr', button: '[data-load-more]' }, async () => { root.children.push(row(true), row(true)); });
  assert.equal(focused, root.children[1]!.children[0]);

  focused = null;
  await loadMore(root as never, { items: 'tbody tr', button: '[data-load-more]' }, async () => { root.children.push(row(false)); });
  assert.equal(focused, root.children[3]); assert.equal(root.children[3]!.tabIndex, -1);

  const button = new El('[data-load-more]'); root.children.push(button); focused = null;
  await loadMore(root as never, { items: 'tbody tr', button: '[data-load-more]' }, async () => {});
  assert.equal(focused, button);

  root.children.pop(); const retry = new El('[role="alert"] button'); root.children.push(retry); focused = null;
  await assert.rejects(loadMore(root as never, { items: 'tbody tr', button: '[data-load-more]' }, async () => { throw new Error('down'); }));
  assert.equal(focused, retry);
});

test('focus the user moved elsewhere while loading is left alone', async () => {
  const root = new El('root', [row(true)]); const elsewhere = new El('input');
  focused = elsewhere;
  await loadMore(root as never, { items: 'tbody tr', button: '[data-load-more]' }, async () => { root.children.push(row(true)); });
  assert.equal(focused, elsewhere);
});
