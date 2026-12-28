// The head of the Teams screen, one state after the other: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { TeamGroupFact, TeamOwnership, TeamsSummary } from '../src/lib/api/flow.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { topline, advice, choose, dayBefore, staleSince } = await import('../src/pages/teams/top.ts');
const { fr } = await import('../src/lib/i18n/teamsBoard.ts');

const catalogue = fr as Record<string, string>;
const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? `?${key}`);
const words = { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { n, ...vars }) };

const sum = (more: Partial<TeamsSummary> = {}): TeamsSummary => ({ topics: 10, groups: 4, none: 0, none_topics: 0, none_groups: 0, late_teams: 0, lent_teams: 1, no_channel: 0, principals: 3, principals_attached: 3, rate: 100, bytes: 1024, ...more });
const team = (name: string, more: Partial<TeamOwnership> = {}) => ({ name, ...more }) as TeamOwnership;
const read = (s: Partial<TeamsSummary> = {}, none: Partial<TeamOwnership> = {}, teams = [team('A'), team('B')]) => ({ summary: sum(s), none: team('', none), teams, words });
const plain = (v: unknown) => String(v).replace(/\s/g, ' ');

test('all owned', () => {
  const r = topline({ ...read(), narrow: false });
  assert.deepEqual([r.verdict.niveau, r.verdict.nom, plain(r.verdict.texte)], ['ok', 'Tout a une équipe', '10 topics et 4 consumer groups']);
  assert.deepEqual(r.items.map((i) => plain(i.valeur)), ['2 équipes', 'aucune', '1 équipe', '3 comptes', '100 msg/s']);
  assert.equal(advice({ ...read(), past: false }), 'Rien. Chaque objet a une équipe, et chaque équipe un canal d’alerte.');
});

test('nobody’s, late teams, and what is not known', () => {
  const s = { none: 3, none_topics: 2, none_groups: 1, late_teams: 2, principals: undefined, rate: undefined };
  const r = topline({ ...read(s), narrow: true });
  assert.deepEqual([r.verdict.nom, plain(r.verdict.texte), r.etat.texte], ['3 à personne', '2 topics et 1 consumer group', '3 sans équipe']);
  assert.deepEqual([r.items[1].niveau, r.items[1].libelle, r.items[3].valeur, r.items[4].valeur], ['bad', 'en retard', '–', '–']);
  assert.match(plain(advice({ ...read(s, { worst: { group: 'g', age_s: 7200, level: 'bad' } }), past: false })), /à g : il a 2 h 00 de retard/);
  assert.equal(advice({ ...read(s), past: true }), null);
  assert.equal(topline({ ...read({}, {}, [team('A', { lag_unknown: 1 })]), narrow: false }).items[1].valeur, '–');
});

test('the object chosen', () => {
  const teams = [team('A'), team('B')];
  assert.deepEqual(choose(null, sum({ none: 1 }), teams), { kind: 'team', name: '-' });
  assert.deepEqual(choose(null, sum(), teams), { kind: 'team', name: 'A' });
  assert.deepEqual(choose({ kind: 'team', name: 'gone' }, sum(), teams), { kind: 'team', name: 'A' });
  assert.deepEqual(choose({ kind: 'topic', name: 'x' }, sum(), teams), { kind: 'topic', name: 'x' });
});

test('a floor says it', () => {
  assert.equal(topline({ ...read(), narrow: false }).items[4].bulle, undefined);
  assert.match(String(topline({ ...read({ rate_partial: true }), narrow: false }).items[4].bulle), /minimum/);
});

test('the team opened is told its late group', () => {
  const open = team('A', { worst: { group: 'g-late', age_s: 120, level: 'bad' } });
  assert.match(plain(advice({ ...read({ none: 2 }), open, past: false })), /g-late.*2 min/);
  assert.doesNotMatch(String(advice({ ...read({ none: 2 }), open: team('A'), past: false })), /g-late/);
});

test('the figures of a day earlier are asked only when the history reaches that far', () => {
  const at = 200_000_000;
  assert.equal(dayBefore(at, undefined), 113_600);
  assert.equal(dayBefore(at, at - 90_000_000), 113_600);
  assert.equal(dayBefore(at, at - 3_600_000), undefined);
});

test('a cluster whose collection is silent is stale, though the call answers', () => {
  assert.equal(staleSince(5000, false, [{ source: 'offsets', state: 'lost' }]), 5);
  assert.equal(staleSince(5000, false, [{ source: 'offsets', state: 'ok' }, { source: 'jmx', state: 'lost' }]), undefined);
  assert.equal(staleSince(5000, true, []), 5);
});

test('a lag not read: not « nothing to do »', () => {
  const given = advice({ ...read({}, {}, [team('A', { lag_unknown: 1 })]), past: false });
  assert.equal(given, catalogue['eq.advice.unread']);
});


test('a mute broker or a partial refusal is not a silent cluster', () => {
  for (const state of ['partial', 'denied']) assert.equal(staleSince(5000, false, [{ source: 'offsets', state }]), undefined);
  for (const state of ['lost', 'late', 'failing', 'never']) assert.equal(staleSince(5000, false, [{ source: 'metadata', state }]), 5);
});

test('a reading of another day says its date', () => {
  assert.match(topline({ ...read(), stale: Date.UTC(2026, 0, 2, 8, 6) / 1000, narrow: false }).verdict.texte, /02\/01.*08:06|01\/02.*08:06/);
});

test('a reading where no group has a delay is not « none late »', () => {
  const none = { ...read(), groups: [{ name: 'a' }, { name: 'b' }] as TeamGroupFact[] };
  const late = topline({ ...none, narrow: false }).items.find((i) => i.id === 'late')!;
  assert.deepEqual([late.valeur, late.niveau, late.indisponible, late.libelle], ['–', undefined, true, catalogue['eq.top.lagUnknown']]);
  assert.equal(advice({ ...none, past: false }), catalogue['eq.advice.unread']);
  const measured = topline({ ...none, groups: [{ name: 'a', age_s: 0 }] as TeamGroupFact[], narrow: false }).items.find((i) => i.id === 'late')!;
  assert.equal(measured.valeur, catalogue['eq.top.none']);
});

test('the topics that no team owns are counted all, the technical ones too', () => {
  const s = { none: 5, none_topics: 4, none_groups: 1 };
  const r = topline({ ...read(s, { technical: 3 }), narrow: false });
  assert.deepEqual([r.verdict.nom, plain(r.verdict.texte), r.etat.texte], ['5 à personne', '4 topics et 1 consumer group', '5 sans équipe']);
  const only = topline({ ...read({ none: 3, none_topics: 3, none_groups: 0 }, { technical: 3 }), narrow: false });
  assert.equal(only.verdict.niveau, 'warn');
});

test('what nobody owns says how it moved since the day before', () => {
  const s = { none: 4, none_topics: 3, none_groups: 1 };
  const nom = (before?: TeamsSummary | null) => topline({ ...read(s), before, narrow: false }).verdict.nom;
  assert.equal(nom(sum({ none: 2 })), '4 à personne, 2 de plus qu’hier');
  assert.equal(nom(sum({ none: 6 })), '4 à personne, 2 de moins qu’hier');
  assert.equal(nom(sum({ none: 4 })), '4 à personne');
  assert.equal(nom(null), '4 à personne');
});

test('a past reading compares with « the day before », not « yesterday »', () => {
  const nom = (none: number) => topline({ ...read({ none: 4, none_topics: 3, none_groups: 1 }), before: sum({ none }), past: true, narrow: false }).verdict.nom;
  assert.equal(nom(2), '4 à personne, 2 de plus que la veille');
  assert.equal(nom(6), '4 à personne, 2 de moins que la veille');
});
