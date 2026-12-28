// The panel of the problems and the map say the value of an object with one function: `npm run test:unit`.
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { test } from 'node:test';

test('the value of an object of a problem is written once', () => {
  const panel = readFileSync(new URL('../src/components/IssuesPanel.svelte', import.meta.url), 'utf8');
  assert.doesNotMatch(panel, /function itemValue/);
  assert.match(panel, /import \{[^}]*\bitemValue\b[^}]*\} from '\.\.\/lib\/issues'/);
});
