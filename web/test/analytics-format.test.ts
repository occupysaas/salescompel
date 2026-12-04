import test from 'node:test';
import assert from 'node:assert/strict';
import { createServer } from 'vite';
import { fileURLToPath } from 'node:url';
import { readFile } from 'node:fs/promises';

test('exact report measures preserve large integers and localize currency, percent, dates and blank groups', async () => {
  const server = await createServer({ root: fileURLToPath(new URL('../', import.meta.url)), optimizeDeps: { noDiscovery: true, include: [] }, server: { middlewareMode: true, watch: null, ws: false }, appType: 'custom' });
  try {
    const { formatMeasure, groupLabel } = await server.ssrLoadModule('/src/analytics/format.ts');
    const { i18n } = await server.ssrLoadModule('/src/i18n.ts');
    assert.equal(formatMeasure(null, 'currency', 'de'), '—');
    assert.equal(formatMeasure('9007199254740993.12', 'currency', 'de'), '9.007.199.254.740.993,12 $');
    assert.equal(formatMeasure('9007199254740993.12', 'currency', 'iw').replace(/[\u200e\u200f]/g, ''), '9,007,199,254,740,993.12 $');
    assert.equal(formatMeasure('0.33333333333333333333333333333333', 'double', 'de'), '0,33333333333333333333333333333333');
    assert.equal(formatMeasure('1.33333333333333333333333333333333', 'int', 'de'), '1,33333333333333333333333333333333');
    assert.equal(formatMeasure('12.50', 'percent', 'de'), '12,5%');
    assert.equal(formatMeasure('2026-12-04', 'date', 'de'), '04.12.2026');
    for (const [locale, blank] of [['en_US', '(blank)'], ['de', '(leer)'], ['fr', '(vide)'], ['pt_BR', '(em branco)'], ['iw', '(ריק)']]) {
      i18n.global.setLocaleMessage(locale, JSON.parse(await readFile(new URL(`../../locales/messages/${locale}.json`, import.meta.url), 'utf8')));
      i18n.global.locale.value = locale;
      assert.equal(groupLabel('(blank)'), blank);
      assert.equal(groupLabel('Customer text'), 'Customer text');
    }
  } finally { await server.close(); }
});
