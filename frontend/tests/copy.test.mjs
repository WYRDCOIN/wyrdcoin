import assert from 'node:assert/strict';
import {readdir, readFile} from 'node:fs/promises';
import test from 'node:test';
import {copy} from '../public/copy.mjs';

for (const page of ['index.html', 'history.html']) {
  test(`${page} references existing wallet copy and mirrors the no-JS fallback`, async () => {
    const html = await readFile(new URL(`../public/${page}`, import.meta.url), 'utf8');
    for (const [, key] of html.matchAll(/data-(?:text|label)="([^"]+)"/g)) {
      assert.equal(typeof copy[key], 'string', key);
    }
    const [, key, fallback] = html.match(/<noscript><p data-text="([^"]+)">([^<]+)<\/p><\/noscript>/);
    assert.equal(fallback, copy[key]);
  });
}

test('JavaScript does not reference deleted copy', async () => {
  const root = new URL('../public/', import.meta.url);
  for (const file of (await readdir(root)).filter(name => name.endsWith('.mjs'))) {
    const source = await readFile(new URL(file, root), 'utf8');
    for (const [, key] of source.matchAll(/(?<!\/)\bcopy\.(\w+)/g)) {
      assert.ok(Object.hasOwn(copy, key), `${file}: ${key}`);
    }
  }
});
