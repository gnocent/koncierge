// The states of objects in the Data, Flow, fleet home and alert views say the words of the levels (v0.42, criterion 3).
import assert from 'node:assert/strict';
import { test } from 'node:test';
import * as alerts from '../src/lib/i18n/alerts.ts';
import * as donnees from '../src/lib/i18n/donnees.ts';
import * as flow from '../src/lib/i18n/flow.ts';
import * as home from '../src/lib/i18n/home.ts';

type Cat = Record<string, string>;
const mods: Record<string, { fr: Cat; en: Cat }> = { alerts, donnees, flow, home } as never;

const W = {
  fr: { ok: 'sain', warn: 'à surveiller', bad: 'à traiter', mute: 'sans mesure' },
  en: { ok: 'healthy', warn: 'to watch', bad: 'to handle', mute: 'no measure' },
};
// [catalogue, key, level]
const keys: [string, string, keyof typeof W.fr][] = [
  ['donnees', 'donnees.flow.link.state.bad', 'bad'], ['donnees', 'donnees.flow.state.bad', 'bad'],
  ['donnees', 'donnees.flow.state.ok', 'ok'], ['donnees', 'donnees.family.none', 'mute'], ['donnees', 'donnees.map.faulty', 'bad'],
  ['flow', 'filter.status.ok', 'ok'], ['flow', 'filter.health.ok', 'ok'], ['flow', 'filter.status.warn', 'warn'],
  ['flow', 'filter.status.bad', 'bad'], ['flow', 'flow.list.bad', 'bad'], ['flow', 'flow.list.mute', 'mute'],
  ['flow', 'flow.show.trouble', 'bad'], ['home', 'health.unknown', 'mute'], ['home', 'fleet.state.warn.short', 'warn'],
  ['alerts', 'al.fr.leg.mute', 'mute'],
];
const banned = {
  fr: ['en difficulté', 'en ordre', 'sans état', 'inconnu', 'à regarder', 'source muette'],
  en: ['in trouble', 'in order', 'no state', 'unknown', 'source mute'],
};

for (const lang of ['fr', 'en'] as const) {
  test(`${lang}: object states say the word of their level`, () => {
    for (const [m, k, lvl] of keys) {
      const v = mods[m][lang][k];
      assert.equal(v?.toLowerCase(), W[lang][lvl], `${m}:${k} = ${v}`);
    }
  });
  test(`${lang}: the map legend lists the four words`, () => {
    const v = mods.donnees[lang]['donnees.map.legend.state'].toLowerCase();
    for (const w of Object.values(W[lang])) assert.ok(v.includes(w), `${w} in ${v}`);
  });
  test(`${lang}: no refused synonym in these keys`, () => {
    const all = [...keys.map(([m, k]) => mods[m][lang][k]), mods.donnees[lang]['donnees.map.legend.state']];
    for (const v of all) {
      const l = v.toLowerCase();
      for (const b of banned[lang]) assert.ok(!l.includes(b), `${b} in ${v}`);
      if (lang === 'en') assert.ok(!/^watch$/.test(l), `bare watch: ${v}`);
    }
  });
}
