import test from 'node:test';
import assert from 'node:assert/strict';
import { linkTarget, markupFormula, parseMarkup } from '../src/records/formula-markup.ts';
import { mountSfc, type FakeElement } from './support/sfc-renderer.ts';

// The server's HYPERLINK and IMAGE values (internal/formula/funcs_more.go): every part HTML-escaped as html.EscapeString does.
const base = 'https://app.example';
const esc = (s: string) => s.replace(/&/g, '&amp;').replace(/'/g, '&#39;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&#34;');
const link = (href: string, name: string, target = '_blank') => `<a href="${esc(href)}" target="${esc(target)}">${esc(name)}</a>`;
const image = (src: string, alt: string, height?: string, width?: string) =>
  `<img src="${esc(src)}" alt="${esc(alt)}"${height === undefined ? '' : ` height="${height}"`}${width === undefined ? '' : ` width="${width}"`} border="0"/>`;
const scripts = ['javascript:alert(1)', 'JaVaScRiPt:alert(1)', 'java\tscript:alert(1)', ' javascript:alert(1)', '&#106;avascript:alert(1)',
  '&#x6A;avascript:alert(1)', 'javascript&colon;alert(1)', 'vbscript:msgbox(1)', 'data:text/html,<b>x</b>', '//evil.example/x', '\\\\evil.example', '/\\evil.example', '\t//evil.example'];

test('a HYPERLINK value becomes a link for http, https, mailto and relative URLs', () => {
  for (const href of ['http://example.com/a?b=1&c=2', 'https://example.com', 'mailto:someone@example.com', '/r/Account/001000000000001AAA', 'page?x="1"&y=\'2\'']) {
    assert.deepEqual(parseMarkup(link(href, 'Open <it> & "go"'), base), { kind: 'link', href, target: '_blank', text: 'Open <it> & "go"' }, href);
  }
  assert.deepEqual(parseMarkup(link('https://example.com', 'Same', '_self'), base), { kind: 'link', href: 'https://example.com', target: '_self', text: 'Same' });
});

test('an IMAGE value becomes an image for http, https and relative URLs', () => {
  assert.deepEqual(parseMarkup(image('https://example.com/a.png', 'A "logo"'), base), { kind: 'image', src: 'https://example.com/a.png', alt: 'A "logo"' });
  assert.deepEqual(parseMarkup(image('/img/flag.png', 'Flag', '16', '24.5'), base), { kind: 'image', src: '/img/flag.png', alt: 'Flag', height: '16', width: '24.5' });
  assert.deepEqual(parseMarkup(image('http://example.com/b.png', '', '', '8'), base), { kind: 'image', src: 'http://example.com/b.png', alt: '', width: '8' });
  assert.deepEqual(parseMarkup(image('mailto:someone@example.com', 'Mail'), base), { kind: 'text', text: image('mailto:someone@example.com', 'Mail') });
});

test('a script, data or protocol-relative URL renders as text, also once more decoded', () => {
  for (const href of scripts) {
    const value = link(href, 'Click');
    assert.deepEqual(parseMarkup(value, base), { kind: 'text', text: value }, JSON.stringify(href));
    const picture = image(href, 'Pic');
    assert.deepEqual(parseMarkup(picture, base), { kind: 'text', text: picture }, JSON.stringify(href));
  }
});

test('a value that is not exactly one of the two shapes is text', () => {
  for (const value of ['plain text', '', '<a href="https://x">n</a>', '<a href="https://x" target="_blank">n</a> tail', ' <a href="https://x" target="_blank">n</a>',
    '<b>bold</b>', '<a href="https://x"y" target="_blank">n</a>', '<a href="https://x" target="_blank">a&nbsp;b</a>', '<a href="https://x" target="_blank">a & b</a>',
    `<a href="https://x" target="_blank">${image('https://x/a.png', 'a')}</a>`, '<img src="https://x/a.png" alt="a"/>', '<img src="https://x/a.png" alt="a" height="-1" border="0"/>',
    '<img src="https://x/a.png" alt="a" width="1" height="2" border="0"/>', '<A HREF="https://x" TARGET="_blank">n</A>', '<a href="https://x" target="_blank" onclick="x">n</a>']) {
    assert.deepEqual(parseMarkup(value, base), { kind: 'text', text: value }, value);
  }
});

test('only a formula whose top-level call is HYPERLINK or IMAGE renders markup', () => {
  for (const formula of ['HYPERLINK("https://x", "n")', ' hyperlink ("https://x")', 'IMAGE("https://x/a.png", "a")', '\n\tImage(Url__c, "a")']) {
    assert.equal(markupFormula(formula), true, formula);
  }
  for (const formula of ['Name', 'IF(x, HYPERLINK("https://x", "n"), "")', 'Name & HYPERLINK("https://x")', 'HYPERLINKS("x")', '', null, undefined]) {
    assert.equal(markupFormula(formula), false, String(formula));
  }
});

test('a link target is a reserved name in lower case, anything else a new tab', () => {
  for (const [target, want] of [['_TOP', '_top'], ['_Self', '_self'], ['_parent', '_parent'], ['_blank', '_blank'], ['evil', '_blank'], ['', '_blank'], [undefined, '_blank']] as const) {
    assert.equal(linkTarget(target), want, String(target));
  }
  assert.deepEqual(parseMarkup(link('https://example.com', 'Up', '_TOP'), base), { kind: 'link', href: 'https://example.com', target: '_top', text: 'Up' });
  assert.deepEqual(parseMarkup(link('https://example.com', 'Named', 'evil'), base), { kind: 'link', href: 'https://example.com', target: '_blank', text: 'Named' });
});

// A lone text child is set as its element's own text.
const texts = (el: FakeElement): string[] => [el, ...el.findAll(() => true)].map(c => c.text).filter(Boolean);
test('FormulaMarkup renders a safe link with noopener and a script link as text', async t => {
  const { root } = await mountSfc('/src/records/FormulaMarkup.vue', { value: link('https://example.com/x', 'Example') }, t);
  const [a] = root.find('a');
  assert.equal(a?.props.href, 'https://example.com/x'); assert.equal(a?.props.target, '_blank'); assert.equal(a?.props.rel, 'noopener noreferrer');
  assert.ok(texts(a!).includes('Example'));
  assert.ok(a!.findAll(c => c.props.class === 'p-sr-only').length, 'a new tab is announced');
  // The note follows the resolved target: an unknown name opens a new tab, _TOP does not.
  const { root: named } = await mountSfc('/src/records/FormulaMarkup.vue', { value: link('https://example.com/x', 'Named', 'evil') }, t);
  const [n] = named.find('a');
  assert.equal(n?.props.target, '_blank'); assert.ok(n!.findAll(c => c.props.class === 'p-sr-only').length, 'an unknown target is announced as a new tab');
  const { root: top } = await mountSfc('/src/records/FormulaMarkup.vue', { value: link('https://example.com/x', 'Top', '_TOP') }, t);
  const [up] = top.find('a');
  assert.equal(up?.props.target, '_top'); assert.equal(up!.findAll(c => c.props.class === 'p-sr-only').length, 0);
  const script = link('JaVaScRiPt:alert(1)', 'Click');
  const { root: unsafe } = await mountSfc('/src/records/FormulaMarkup.vue', { value: script }, t);
  assert.equal(unsafe.find('a').length, 0); assert.ok(texts(unsafe).includes(script));
});

test('FormulaMarkup renders a safe image and a data image as text', async t => {
  const { root } = await mountSfc('/src/records/FormulaMarkup.vue', { value: image('/logo.png', 'Logo', '10', '20') }, t);
  const [img] = root.find('img');
  assert.deepEqual([img?.props.src, img?.props.alt, img?.props.height, img?.props.width], ['/logo.png', 'Logo', '10', '20']);
  const data = image('data:image/svg+xml,<svg/>', 'x');
  const { root: unsafe } = await mountSfc('/src/records/FormulaMarkup.vue', { value: data }, t);
  assert.equal(unsafe.find('img').length, 0); assert.ok(texts(unsafe).includes(data));
});

test('FieldValue renders a HYPERLINK formula value through FormulaMarkup and other text as text', async t => {
  const value = link('https://example.com', 'Site');
  const field = { name: 'Site__c', type: 'string', length: 1300, nillable: true, createable: false, updateable: false, calculated: true, calculatedFormula: 'HYPERLINK("https://example.com", "Site")' };
  const { root } = await mountSfc('/src/records/FieldValue.vue', { object: 'Account', record: { Site__c: value }, field, currency: 'USD' }, t);
  assert.equal(root.find('a')[0]?.props.href, 'https://example.com');
  const { root: plain } = await mountSfc('/src/records/FieldValue.vue', { object: 'Account', record: { Site__c: value }, field: { ...field, calculated: false }, currency: 'USD' }, t);
  assert.equal(plain.find('a').length, 0); assert.ok(texts(plain).includes(value));
  // A formula that passes a user's text through is text, even when that text has a link's exact shape.
  const spoof = link('https://evil.example', 'Click', '_top');
  for (const calculatedFormula of ['Name', 'IF(true, Name, HYPERLINK("https://x", "n"))', undefined]) {
    const { root: passed } = await mountSfc('/src/records/FieldValue.vue', { object: 'Account', record: { Site__c: spoof }, field: { ...field, calculatedFormula }, currency: 'USD' }, t);
    assert.equal(passed.find('a').length, 0, String(calculatedFormula)); assert.ok(texts(passed).includes(spoof), String(calculatedFormula));
  }
});
