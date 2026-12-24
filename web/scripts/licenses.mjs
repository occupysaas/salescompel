// Prints the licence texts of the web app's fonts and of every package it
// depends on at run time. Run it after `npm ci`.
import { readFileSync, readdirSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { join } from 'node:path';

const web = fileURLToPath(new URL('..', import.meta.url));
const lock = JSON.parse(readFileSync(join(web, 'package-lock.json'), 'utf8'));
// An optional peer of Vue and Pinia for type checking, never bundled.
const notShipped = new Set(['typescript']);

const mit = `Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
`;

function section(title, texts) {
  process.stdout.write(`${title}\n${'-'.repeat(40)}\n\n${texts.join('\n')}\n\n\n`);
}

section('Glacial Indifference (fonts)', [readFileSync(join(web, 'src/assets/fonts/OFL.txt'), 'utf8')]);
for (const path of Object.keys(lock.packages).sort()) {
  const entry = lock.packages[path];
  const name = path.split('node_modules/').pop();
  if (!path || entry.dev || entry.devOptional || entry.optional || notShipped.has(name)) continue;
  const dir = join(web, path);
  const files = readdirSync(dir).filter(f => /^(licen[cs]e|copying|notice)/i.test(f)).sort();
  const texts = files.map(f => readFileSync(join(dir, f), 'utf8'));
  if (texts.length === 0) {
    const { author } = JSON.parse(readFileSync(join(dir, 'package.json'), 'utf8'));
    const holder = typeof author === 'string' ? author : author?.name;
    if (entry.license !== 'MIT' || !holder) throw new Error(`no licence file in ${name} ${entry.version}`);
    texts.push(`(The package holds no licence file. Its package.json names the author and MIT.)\n\nCopyright (c) ${holder}\n\n${mit}`);
  }
  section(`${name} ${entry.version} (${entry.license})`, texts);
}
