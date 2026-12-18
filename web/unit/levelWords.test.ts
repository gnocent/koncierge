// The severities of events, alerts and rules say the words of the levels (v0.42, criterion 3). `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import * as alerts from '../src/lib/i18n/alerts.ts';
import * as compose from '../src/lib/i18n/compose.ts';
import * as flow from '../src/lib/i18n/flow.ts';
import * as home from '../src/lib/i18n/home.ts';
import * as settings from '../src/lib/i18n/settings.ts';

type Cat = Record<string, string>;
const mods: Record<string, { fr: Cat; en: Cat }> = { alerts, compose, flow, home, settings } as never;

const sev = (p: string) => [`${p}.severe`, `${p}.warn`, `${p}.info`];
const one = (p: string) => sev(p).flatMap((k) => [`${k}.one`, `${k}.other`]);
// The keys that name a degree of severity, by catalogue.
const keys: Record<string, string[]> = {
  alerts: [
    'events.fr.legend.severe', 'events.state.severe', 'events.advice.severe', 'events.fig.severe', 'events.fig.severe.tip',
    'events.severity.info', 'events.severity.warn', 'events.severity.severe', 'events.level.warn', 'events.level.severe',
    'al.sum.severe', 'al.filter.sev.severe', 'al.filter.sev.watch', 'al.fr.leg.severe', 'al.advice.severe.one',
    'al.advice.severe.other', 'rules.err.bad_severity',
  ],
  compose: sev('photoText.severity'),
  home: [
    'legend.severe', 'panel.severe.one', 'panel.severe.other', 'panel.calm', 'band.events', ...sev('fleet.level'),
    ...one('fleet.ind'), ...one('fleet.pill'), 'issue.cert_expiring.severe', 'fact.cert.severe', 'fact.cert.severeMany',
    'fact.cert.warn', ...one('home.syn.cnt'),
  ],
  settings: ['settings.form.alerts.warn', 'settings.form.alerts.severe', 'settings.form.alerts.err.severe', 'settings.form.alerts.certsSummary'],
  flow: ['curve.warnFrom', 'curve.badFrom', 'curve.warnUnder', 'curve.badUnder'],
};
const banned = {
  fr: ['grave', 'graves', 'sévère', 'sévères', 'alerte', 'alertes', 'élevé', 'élevés', 'moyen', 'moyens', 'faible', 'faibles', 'critique', 'critiques', 'avertissement', 'avertissements', 'avertit'],
  en: ['severe', 'warning', 'warnings', 'high', 'medium', 'low', 'critical'],
};
const word = (w: string) => new RegExp(`(^|[^\\p{L}])${w}(?![\\p{L}])`, 'iu');

for (const lang of ['fr', 'en'] as const) {
  test(`${lang}: no synonym of a level in the severity keys`, () => {
    const bad: string[] = [];
    for (const [m, ks] of Object.entries(keys)) {
      for (const k of ks) {
        const v0 = mods[m][lang][k];
        const v = v0?.replace(/\{[^}]*\}/g, '');
        if (v === undefined) { bad.push(`${m}:${k} missing`); continue; }
        for (const w of banned[lang]) if (word(w).test(v)) bad.push(`${m}:${k} says « ${w} » in « ${v0} »`);
      }
    }
    assert.deepEqual(bad, []);
  });
}

test('the degrees say exactly the words of the levels', () => {
  const a = alerts;
  assert.deepEqual(['severe', 'warn', 'info'].map((s) => a.fr[`events.severity.${s}`]), ['à traiter', 'à surveiller', 'pour info']);
  assert.deepEqual(['severe', 'warn', 'info'].map((s) => a.en[`events.severity.${s}`]), ['to handle', 'to watch', 'for info']);
  assert.equal(a.fr['al.filter.sev.severe'], 'À traiter');
  assert.equal(a.fr['al.filter.sev.watch'], 'À surveiller');
  assert.equal(a.en['al.filter.sev.severe'], 'To handle');
  assert.equal(a.en['al.filter.sev.watch'], 'To watch');
  assert.deepEqual(['severe', 'warn', 'info'].map((s) => compose.fr[`photoText.severity.${s}`]), ['À TRAITER', 'À SURVEILLER', 'POUR INFO']);
  assert.deepEqual(['severe', 'warn', 'info'].map((s) => compose.en[`photoText.severity.${s}`]), ['TO HANDLE', 'TO WATCH', 'FOR INFO']);
});
