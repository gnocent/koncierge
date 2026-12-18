// The states of the objects (frame, topic, home/place, groups band) say exactly the words of the levels (v0.42, criterion 3). `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import * as bricks from '../src/lib/i18n/bricks.ts';
import * as frame from '../src/lib/i18n/frame.ts';
import * as groups from '../src/lib/i18n/groups.ts';
import * as physique from '../src/lib/i18n/physique.ts';
import * as topics from '../src/lib/i18n/topics.ts';

type Cat = Record<string, string>;
const mods: Record<string, { fr: Cat; en: Cat }> = { bricks, frame, groups, physique, topics } as never;

const words = {
  fr: { ok: 'Sain', warn: 'À surveiller', bad: 'À traiter', mute: 'Sans mesure' },
  en: { ok: 'Healthy', warn: 'To watch', bad: 'To handle', mute: 'No measure' },
};
// [catalogue, key, level]
const keys: [string, string, 'ok' | 'warn' | 'bad' | 'mute'][] = [
  ['frame', 'frame.state.ok', 'ok'], ['frame', 'frame.state.warn', 'warn'], ['frame', 'frame.state.bad', 'bad'], ['frame', 'frame.state.mute', 'mute'],
  ['bricks', 'bricks.pill.ok', 'ok'], ['bricks', 'bricks.pill.warn', 'warn'], ['bricks', 'bricks.pill.bad', 'bad'], ['bricks', 'bricks.pill.mute', 'mute'],
  ['topics', 'topic.state.ok', 'ok'], ['topics', 'topic.state.warn', 'warn'], ['topics', 'topic.state.bad', 'bad'], ['topics', 'topic.state.mute', 'mute'],
  ...(['home', 'place'] as const).flatMap((p) => (['ok', 'warn', 'bad', 'mute'] as const).map((l) => ['physique', `phys.${p}.state.${l}`, l] as [string, string, typeof l])),
  ['groups', 'groups.band.trouble', 'bad'],
];
const banned = {
  fr: ['tout va bien', 'rien à signaler', 'en difficulté', 'en défaut', 'sans état', 'source muette', 'inconnu', 'ok'],
  en: ['all is well', 'nothing to report', 'in trouble', 'faulty', 'no state', 'silent source', 'unknown', 'ok'],
};
const word = (w: string) => new RegExp(`(^|[^\\p{L}])${w}(?![\\p{L}])`, 'iu');

for (const lang of ['fr', 'en'] as const) {
  test(`${lang}: the object states say exactly the words of the levels`, () => {
    const bad: string[] = [];
    for (const [m, k, l] of keys) {
      const v = mods[m][lang][k];
      if (v === undefined) { bad.push(`${m}:${k} missing`); continue; }
      if (v.toLowerCase() !== words[lang][l].toLowerCase()) bad.push(`${m}:${k} says « ${v} », expected « ${words[lang][l]} »`);
      for (const w of banned[lang]) if (word(w).test(v)) bad.push(`${m}:${k} says « ${w} »`);
    }
    assert.deepEqual(bad, []);
  });
}

// The class of a lag that does not drain is a trend, not a level: a group to watch can be in it, so it does not borrow « à traiter ».
test('the lagtrend class of the groups is not a word of the levels', () => {
  assert.equal(groups.fr['lagtrend.class.act'], 'à résorber');
  assert.equal(groups.en['lagtrend.class.act'], 'not draining');
});
