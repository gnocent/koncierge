// A rate read from the data is written by `rate()`, or in full by `fullRate()`, never by `num()`, which keeps three decimals (v0.59:
// « 59,958 msg/s »), nor by `num(Math.round())`, which says 0 of a slow one. The two files left out write a rate that someone set, a
// whole number. `npm run test:unit`.
import assert from 'node:assert/strict';
import { readdirSync, readFileSync } from 'node:fs';
import { test } from 'node:test';

const src = new URL('../src/', import.meta.url);
const set = ['components/ActionPlanView.svelte', 'pages/Replays.svelte'];

test('no raw rate goes through num()', () => {
  const found: string[] = [];
  for (const file of readdirSync(src, { recursive: true, encoding: 'utf8' })) {
    if (!/\.(svelte|ts)$/.test(file) || set.includes(file)) continue;
    const text = readFileSync(new URL(file, src), 'utf8');
    // Only the `num` of lib/format: other files have a parser of the same name.
    if (!/import \{[^}]*\bnum\b[^}]*\} from '[./]*(lib\/)?format'/.test(text)) continue;
    text.split('\n').forEach((line, i) => {
      if (/\bnum\(\s*(Math\.round\()?[\w.?!]*\.rate\b/.test(line)) found.push(`${file}:${i + 1}`);
    });
  }
  assert.deepEqual(found, []);
});
