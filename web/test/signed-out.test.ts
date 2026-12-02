import test from 'node:test';
import assert from 'node:assert/strict';
import { fileURLToPath } from 'node:url';
import { readFile } from 'node:fs/promises';
import { createServer } from 'vite';
import { createSSRApp, h } from 'vue';
import { renderToString } from 'vue/server-renderer';
import { createRouter, createMemoryHistory } from 'vue-router';
test('failed sign-in renders a localized message and normal Sign in button', async () => {
  const server = await createServer({ root: fileURLToPath(new URL('../', import.meta.url)), cacheDir: '/tmp/p36-signin-cache', optimizeDeps: { noDiscovery: true, include: [] }, server: { middlewareMode: true, watch: null, ws: false }, appType: 'custom' });
  try {
    const { default: View } = await server.ssrLoadModule('/src/app/SignedOut.vue');
    const { i18n } = await server.ssrLoadModule('/src/i18n.ts');
    const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/signed-out', component: {} }] });
    await router.push('/signed-out?reason=signInFailed');
    for (const code of ['en_US', 'fr', 'de', 'pt_BR', 'iw']) {
      const messages = JSON.parse(await readFile(new URL(`../../locales/messages/${code}.json`, import.meta.url), 'utf8'));
      const expectedMessage = messages['app.signInFailed'];
      const expectedRetry = messages['app.signIn'];
      assert.ok(expectedMessage);
      i18n.global.setLocaleMessage(code, messages); i18n.global.locale.value = code;
      const app = createSSRApp({ render: () => h(View) }); app.use(router).use(i18n);
      const html = await renderToString(app);
      assert.ok(html.includes(expectedMessage), `${code}: ${html}`);
      assert.match(html, /<button[^>]*>/); assert.ok(html.includes(expectedRetry));
      assert.doesNotMatch(html, /invalid_request|invalid_grant/);
    }
  } finally { await server.close(); }
});
