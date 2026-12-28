// No text names a tab of the consumer group that no longer exists: a link says the view it leads to. `npm run test:unit`.
import assert from 'node:assert/strict';
import { readdirSync } from 'node:fs';
import { test } from 'node:test';

const dir = new URL('../src/lib/i18n/', import.meta.url);
const GONE = { fr: /onglet (Rétention|Répartition|Accès)/, en: /\b(Retention|Access) tab\b/ };

test('no text names the Retention, Balance or Access tab', async () => {
  const found: string[] = [];
  for (const file of readdirSync(dir).sort()) {
    const catalogue = await import(new URL(file, dir).href);
    for (const lang of ['fr', 'en'] as const) {
      for (const [key, text] of Object.entries(catalogue[lang] as Record<string, string>)) {
        if (GONE[lang].test(text)) found.push(`${file} ${lang} ${key}`);
      }
    }
  }
  assert.deepEqual(found, []);
});
