import assert from 'node:assert/strict';
import { test } from 'node:test';
import { en, fr } from '../src/lib/i18n/placeBoard.ts';

// The words of the measure that stands out are asked for by its name (`pb.times.${measure}`): a missing one would show its key.
test('each measure that may stand out has its words, in both languages', () => {
  for (const words of [fr, en] as Record<string, string>[]) {
    for (const measure of ['bytes_in', 'bytes_out', 'leaders', 'disk']) {
      for (const at of ['pb.times', 'pb.alone', 'pb.place.times', 'pb.place.more']) assert.ok(words[`${at}.${measure}`], `${at}.${measure}`);
    }
  }
});
