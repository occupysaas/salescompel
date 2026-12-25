// Renders one of the app's components to HTML with the English texts.
import { createServer } from 'vite';
import { fileURLToPath } from 'node:url';
import { readFile } from 'node:fs/promises';
import { createSSRApp, h, type Component } from 'vue';
import { renderToString } from 'vue/server-renderer';
import { createRouter, createMemoryHistory } from 'vue-router';
import { createPinia } from 'pinia';

export async function renderer() {
  const server = await createServer({ root: fileURLToPath(new URL('../', import.meta.url)), optimizeDeps: { noDiscovery: true, include: [] }, server: { middlewareMode: true, watch: null, ws: false }, appType: 'custom' });
  const { i18n } = await server.ssrLoadModule('/src/i18n.ts');
  i18n.global.setLocaleMessage('en_US', JSON.parse(await readFile(new URL('../../locales/messages/en_US.json', import.meta.url), 'utf8')));
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:pathMatch(.*)*', component: {} }] });
  await router.push('/');
  return {
    load: (path: string): Promise<Record<string, any>> => server.ssrLoadModule(path),
    async render(path: string, props: Record<string, unknown> = {}, slot?: () => unknown): Promise<string> {
      const { default: component } = await server.ssrLoadModule(path) as { default: Component };
      const app = createSSRApp({ render: () => h(component, props, slot ? { default: slot } : undefined) });
      app.use(createPinia()).use(router).use(i18n);
      return (await renderToString(app)).replace(/<!--[\s\S]*?-->/g, '');
    },
    close: () => server.close(),
  };
}
