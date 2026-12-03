import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';

test('every literal translation key rendered by the list-view and search components exists in all catalogs', async () => {
  const keys = new Set<string>();
  for (const file of [
    'records/ListViewEditor.vue',
    'records/ListViewPicker.vue',
    'records/FilterRow.vue',
    'records/ObjectListView.vue',
    'search/GlobalSearch.vue',
    'search/SearchResults.vue',
  ]) {
    const source = await readFile(
      new URL(`../src/${file}`, import.meta.url),
      'utf8',
    );
    // Include literals in conditional t() arguments, not just t('key').
    for (const call of source.matchAll(/\bt\(([\s\S]*?)\)/g)) {
      for (const literal of call[1]!.matchAll(
        /['"]([A-Za-z][\w]*(?:\.[\w]+)+)['"]/g,
      ))
        keys.add(literal[1]!);
    }
  }
  const english = JSON.parse(
    await readFile(
      new URL('../../locales/messages/en_US.json', import.meta.url),
      'utf8',
    ),
  );
  // These include dynamically selected group, operator and error-message keys.
  for (const key of Object.keys(english).filter((k) =>
    k.startsWith('listView.') || k.startsWith('search.'),
  ))
    keys.add(key);
  for (const code of ['en_US', 'de', 'fr', 'pt_BR', 'iw']) {
    const messages = JSON.parse(
      await readFile(
        new URL(`../../locales/messages/${code}.json`, import.meta.url),
        'utf8',
      ),
    );
    for (const key of keys) assert.ok(messages[key], `${code}: ${key}`);
  }
});
