import test from 'node:test';
import assert from 'node:assert/strict';
import { renderer } from './home-render.ts';

test('a chart names its bars, offers a table and escapes its labels', async () => {
  const r = await renderer();
  try {
    const props = { title: 'Won by month', kind: 'columns', axis: 'Month', measure: 'Amount', format: (v: number) => `$${v}.00`, short: (v: number) => `$${v}`,
      label: (p: { label: string }) => p.label, points: [{ label: 'Nov', value: 10 }, { label: '<b>Dec</b>', value: 40 }] };
    const chart = (more: object = {}) => r.render('/src/home/HomeChart.vue', { ...props, ...more });
    let html = await chart();
    assert.match(html, /<figure[^>]*aria-label="Won by month"/);
    assert.equal(html.match(/tabindex="0"/g)?.length, 2);
    assert.match(html, /aria-label="Nov: \$10\.00"/);
    assert.match(html, /&lt;b&gt;Dec&lt;\/b&gt;/); assert.doesNotMatch(html, /<b>/);
    assert.match(html, /aria-pressed="false"[^>]*>Show as a table/); assert.doesNotMatch(html, /<table/);
    assert.match(html, />\$40</, 'the largest column shows its value');
    assert.doesNotMatch(html, />\$10</);

    html = await chart({ table: true });
    assert.match(html, /aria-pressed="true"/); assert.match(html, /<caption[^>]*>Won by month/);
    assert.match(html, /<th scope="col"[^>]*>Month/); assert.match(html, /<th scope="col"[^>]*>Amount/);
    assert.match(html, /<th scope="row"[^>]*><bdi[^>]*>Nov<\/bdi><\/th><td[^>]*><bdi[^>]*>\$10\.00/); assert.doesNotMatch(html, /tabindex="0"/);

    html = await chart({ kind: 'bars', note: (p: { count?: number }) => `Deals: ${p.count}`, points: [{ label: 'Prospecting', value: 5, count: 3 }] });
    assert.match(html, /Prospecting/); assert.match(html, /\$5\.00/); assert.match(html, /Deals: 3/);

    html = await chart({ points: [{ label: 'Nov', value: 0 }] });
    assert.match(html, /There is nothing to show yet\./); assert.doesNotMatch(html, /<button|NaN/);
  } finally { await r.close(); }
});
