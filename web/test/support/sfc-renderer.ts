import type { TestContext } from 'node:test';
import { readFile } from 'node:fs/promises';
import { posix } from 'node:path';
import * as Vue from 'vue';
import { parse, compileScript } from '@vue/compiler-sfc';
import { compile } from '@vue/compiler-dom';
import { createServer, transformWithEsbuild } from 'vite';

// A minimal stand-in for a DOM element: enough to drive a component's real template and handlers.
export class FakeElement {
  tag: string;
  text = ''; open = false; isConnected = true;
  props: Record<string, any> = {};
  children: FakeElement[] = [];
  parent: FakeElement | null = null;
  onFocus: (el: FakeElement) => void = () => {};
  constructor(tag: string) { this.tag = tag; }
  focus() { this.onFocus(this); }
  hasAttribute(name: string) { return this.props[name] !== undefined; }
  setAttribute(name: string, value: string) { this.props[name] = value; }
  get type(): string { return this.props.type ?? ''; }
  get disabled(): boolean { return !!this.props.disabled; }
  get name(): string { return this.props.name ?? ''; }
  // Supports a bare tag name only.
  closest(tag: string): FakeElement | null { return this.tag === tag ? this : this.parent?.closest(tag) ?? null; }
  get options() { return this.find('option'); }
  listeners: Record<string, ((event: unknown) => void)[]> = {};
  addEventListener(type: string, listener: (event: unknown) => void) { (this.listeners[type] ??= []).push(listener); }
  removeEventListener(type: string, listener: (event: unknown) => void) { this.listeners[type] = (this.listeners[type] ?? []).filter(l => l !== listener); }
  // Runs listeners added with addEventListener (such as v-model's), with this element as the target.
  dispatch(type: string) { for (const listener of this.listeners[type] ?? []) listener({ target: this }); }
  showModal() { this.open = true; }
  close() { this.open = false; }
  findAll(match: (el: FakeElement) => boolean): FakeElement[] {
    return this.children.flatMap(el => [...(match(el) ? [el] : []), ...el.findAll(match)]);
  }
  find(tag: string): FakeElement[] { return this.findAll(el => el.tag === tag); }
  // Supports comma separated lists of `tag`, `tag[attr]` and `[attr]` (with optional :not(...) suffixes ignored).
  querySelectorAll(selector: string): FakeElement[] {
    const parts = selector.split(/,\s*(?![^[]*\])/).map(part => /^([a-z0-9]*)(?:\[([\w-]+)\])?/.exec(part.trim())!);
    return this.findAll(el => !el.tag.startsWith('#') && parts.some(([, tag, attr]) =>
      (!tag || el.tag === tag) && (!attr || el.props[attr] !== undefined)));
  }
  querySelector(selector: string): FakeElement | null { return this.querySelectorAll(selector)[0] ?? null; }
}

// Loads the SFC (and the .vue files it imports) and swaps the server-side render for the client template,
// so the real template and handlers run against the fake elements. Components are patched in place.
async function clientComponent(server: Server, path: string, seen: Set<string>): Promise<any> {
  const { default: component } = await server.ssrLoadModule(path);
  if (seen.has(path)) return component;
  seen.add(path);
  const { descriptor } = parse(await readFile(new URL('../..' + path, import.meta.url), 'utf8'));
  const { bindings, imports } = compileScript(descriptor, { id: path });
  for (const { source } of Object.values(imports ?? {})) {
    if (source.endsWith('.vue')) await clientComponent(server, posix.join(posix.dirname(path), source), seen);
  }
  const isTS = descriptor.scriptSetup?.lang === 'ts' || descriptor.script?.lang === 'ts';
  const { code } = compile(descriptor.template!.content, { mode: 'function', prefixIdentifiers: true, bindingMetadata: bindings, isTS });
  // Templates may use TypeScript in expressions (`$event.target as HTMLInputElement`); strip it before evaluating.
  const body = isTS ? (await transformWithEsbuild(`(function (Vue) {${code}\n})`, path + '.ts', { loader: 'ts' })).code : `(function (Vue) {${code}\n})`;
  component.render = (0, eval)(body)(Vue);
  delete component.ssrRender;
  return component;
}

export type Server = Awaited<ReturnType<typeof createServer>>;
export async function startServer(t: TestContext): Promise<Server> {
  const server = await createServer({ server: { middlewareMode: true, watch: null, ws: false }, optimizeDeps: { noDiscovery: true } });
  t.after(() => server.close());
  return server;
}

// Pass `server` when the test also loads modules itself (e.g. session state) so both share one module graph.
// `install` runs before mounting, for plugins (a router) and provided values.
export async function mountSfc(path: string, props: Record<string, unknown>, t: TestContext, server?: Server, install?: (app: Vue.App) => void) {
  server ??= await startServer(t);
  const component = await clientComponent(server, path, new Set());
  let active: FakeElement | undefined;
  const track = (el: FakeElement) => { el.onFocus = found => { active = found; }; return el; };
  const renderer = Vue.createRenderer<FakeElement, FakeElement>({
    createElement: tag => Vue.markRaw(track(new FakeElement(tag))), createText: text => Object.assign(track(new FakeElement('#text')), { text }), createComment: () => track(new FakeElement('#comment')),
    setText(el, text) { el.text = text; }, setElementText(el, text) { el.text = text; },
    patchProp(el, key, _, value) { el.props[key] = value; },
    insert(el, parent, before) { el.parent = parent; parent.children.splice(before ? parent.children.indexOf(before) : parent.children.length, 0, el); },
    remove(el) { if (el.parent) el.parent.children.splice(el.parent.children.indexOf(el), 1); },
    parentNode: el => el.parent, nextSibling: el => el.parent?.children[el.parent.children.indexOf(el) + 1] ?? null,
  });
  const root = track(new FakeElement('root'));
  // Components read `document.activeElement` and `document.querySelector`; tests may reassign the latter.
  const previous = (globalThis as any).document;
  (globalThis as any).document = { get activeElement() { return active; }, querySelector: () => null, querySelectorAll: () => [] };
  const app = renderer.createApp(() => Vue.h(component, { ...props }));
  app.provide(Symbol.for('v-scx'), {}); install?.(app); app.mount(root); t.after(() => app.unmount());
  t.after(() => { (globalThis as any).document = previous; }); // registered last, so it runs after the unmount
  // `element` makes extra elements (an opener, a page heading) whose focus() the helper tracks too.
  return { root, focused: () => active, app, element: (tag: string) => track(new FakeElement(tag)) };
}
