// When a detail that shows up folds the assistant: `npm run test:unit`.
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { test } from 'node:test';
import { justClicked } from '../src/lib/justClicked.ts';

test('only a click or a key just made folds the assistant, never one from before the question', () => {
  assert.equal(justClicked(0, 5_000), false);
  assert.equal(justClicked(1_000, 30_000), false);
  assert.equal(justClicked(5_000, 5_400), true);
  const panel = readFileSync(new URL('../src/components/frame/SidePanel.svelte', import.meta.url), 'utf8');
  assert.equal(panel.match(/justClicked\(touchedAt/g)?.length, 2);
});
