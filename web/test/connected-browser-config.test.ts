import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile, readdir } from 'node:fs/promises';
import { matchesGlob } from 'node:path';
import ts from 'typescript';
import { connectedBrowserCoverage } from '../../compat/clients/node/src/candidate-acceptance-browser-coverage.ts';

const escape = (text: string) => text.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
// Inspect declarations without importing or executing browser tests. Interpolated
// titles match coverage names; the acceptance gate verifies their actual values.
function titles(source: string): RegExp[] {
  const patterns: RegExp[] = [];
  const tree = ts.createSourceFile('spec.ts', source, ts.ScriptTarget.Latest, true);
  function visit(node: ts.Node) {
    if (ts.isCallExpression(node) && ts.isIdentifier(node.expression) && node.expression.text === 'test') {
      const title = node.arguments[0];
      if (title && ts.isStringLiteralLike(title)) patterns.push(new RegExp('^' + escape(title.text) + '$'));
      else if (title && ts.isTemplateExpression(title)) patterns.push(new RegExp('^' + escape(title.head.text) + title.templateSpans.map(span => '.+' + escape(span.literal.text)).join('') + '$'));
    }
    ts.forEachChild(node, visit);
  }
  visit(tree);
  return patterns;
}

test('every spec declaring connected browser coverage is selected by testMatch', async () => {
  const oauth = process.env.CANDIDATE_OAUTH_AUTHORIZE_URL;
  delete process.env.CANDIDATE_OAUTH_AUTHORIZE_URL;
  try {
    const { default: config } = await import('../playwright.config.ts');
    const matches = [config.testMatch].flat().filter((p): p is string | RegExp => p !== undefined);
    const dir = new URL('./', import.meta.url);
    const specs = await Promise.all((await readdir(dir)).filter(file => file.endsWith('.spec.ts')).map(async file => ({ file, titles: titles(await readFile(new URL(file, dir), 'utf8')) })));
    for (const name of connectedBrowserCoverage) {
      const owners = specs.filter(spec => spec.titles.some(pattern => pattern.test(name)));
      assert.ok(owners.length, `No spec declares connected coverage: ${name}`);
      for (const { file } of owners) assert.ok(matches.some(pattern => typeof pattern === 'string' ? matchesGlob(file, pattern) : pattern.test(file)), `${file} declares ${name} but is absent from testMatch`);
    }
  } finally {
    if (oauth !== undefined) process.env.CANDIDATE_OAUTH_AUTHORIZE_URL = oauth;
  }
});

test('search, list-view and report journeys are selected and type-checked', async () => {
  const source = await readFile(new URL('../playwright.config.ts', import.meta.url), 'utf8');
  const config = JSON.parse(await readFile(new URL('../tsconfig.json', import.meta.url), 'utf8'));
  for (const file of ['list-views.spec.ts', 'search.spec.ts', 'reports.spec.ts', 'leads.spec.ts']) {
    assert.ok(source.includes(`"${file}"`), `${file} is selected by Playwright`);
    assert.ok(config.include.includes(`test/${file}`), `${file} is type-checked`);
  }
});
