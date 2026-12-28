// The verdict and the figures at the head of the Consumers tab of a topic: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { TopicReaderPlace } from '../src/lib/api/topics.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { readerFacts } = await import('../src/pages/topic/readers/facts.ts');
const { topline } = await import('../src/pages/topic/readers/top.ts');
const { fr } = await import('../src/lib/i18n/topicReaders.ts');

const catalogue = fr as Record<string, string>;
const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? `?${key}`);
const words = { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { ...vars, n }) } as never;

const H = 3_600_000, NOW = 1_798_114_267_000;
const group = (name: string, over: Partial<TopicReaderPlace> = {}): TopicReaderPlace => ({ group: name, state: 'Stable', members: 3, rate: 10, lag: 0, ...over });
const late = (name: string, ms: number, over: Partial<TopicReaderPlace> = {}) => group(name, { lag: 100, behind: { lo: ms, hi: ms, age: ms }, ...over });
const head = (items: TopicReaderPlace[], produced: number | undefined = 40, kept = {}) => {
  const facts = readerFacts({ at: NOW, live: true, items }, undefined);
  const { verdict, items: tiles } = topline({ facts, produced, kept, words });
  const said = Object.fromEntries(tiles.map((i) => [i.id, i.valeur]));
  return { level: verdict.niveau, name: verdict.nom, text: verdict.texte, said, tiles };
};
const plain = (s: string) => s.replace(/\s/g, ' ');

test('behind', () => {
  const r = head([late('fraud', 57 * 60_000, { catchup: { state: 'never' } }), group('pay')]);
  assert.deepEqual([r.level, r.name, r.text], ['bad', '1 consumer group sur 2 en retard', 'fraud']);
  assert.deepEqual([plain(r.said.oldest), plain(r.said.unread), r.said.never, r.said.members], ['57 min', '100', '1 ne suit pas', '6 membres']);
  assert.equal(head([late('a', 120_000), group('b')]).level, 'warn', 'under five minutes');
  assert.equal(head([late('a', H), late('b', H)]).text, 'd’abord a');
  // The oldest is not that of the first named: whose it is, is said.
  const label = (...items: TopicReaderPlace[]) => head(items).tiles.find((i) => i.id === 'oldest')!.libelle;
  assert.equal(label(late('a', H), late('b', H)), 'plus ancien non lu');
  assert.equal(label(late('a', H), late('old', 6 * H, { members: 0, state: 'Empty', rate: 0, catchup: { state: 'stopped' } })), 'plus ancien, old');
});

test('up to date, all of them measured', () => {
  const r = head([group('a'), group('b')]);
  assert.deepEqual([r.level, r.name, r.said.oldest, r.said.never], ['ok', 'Les 2 consumer groups sont à jour', 'aucun', 'tous suivent']);
  assert.equal(head([group('a')]).name, 'Son consumer group est à jour');
});

test('one not measured is written, and nothing is green', () => {
  const r = head([group('a'), group('b', { lag: 5 })]);
  assert.deepEqual([r.level, r.name, r.text], ['mute', '1 consumer group sur 2 pas mesuré', '1 autre à jour']);
  assert.deepEqual([r.said.oldest, r.said.never], ['–', undefined]);
  assert.equal(head([late('a', H), group('b', { lag: 5 })]).text, 'a · 1 pas mesuré');
  assert.equal(head([group('a', { lag: undefined })]).text, 'aucun n’est dit à jour');
  const some = head([late('a', H), group('b', { lag: undefined, rate_unknown: true })]).said;
  assert.deepEqual([some.unread, plain(some.oldest), plain(some.read)], ['≥ 100', '≥ 1 h 00', '≥ 10 msg/s']);
});

test('the only reader is stopped', () => {
  const r = head([late('old', 12 * 24 * H, { members: 0, lag: 1000, lost_messages: 400 })]);
  assert.deepEqual([r.level, r.name, r.text], ['bad', 'Son seul consumer group est arrêté', 'old']);
  assert.deepEqual(r.tiles.map((i) => i.id), ['idle', 'unread', 'erased', 'readable', 'produced']);
  assert.equal(plain(r.said.readable), '600');
});

test('nobody', () => {
  const r = head([], 40, { messages: 1000, copies: 3 });
  assert.deepEqual([r.level, r.name], ['mute', 'Personne ne lit ce topic']);
  assert.deepEqual([r.said.disks, r.said.retention, plain(r.said.produced)], ['–', '–', '40 msg/s']);
});

test('a crowd with a stopped one: it has its figure, the unread go to its bubble', () => {
  const r = head([late('a', H), late('b', 48 * H, { members: 0, last_advance: NOW - 48 * H }), ...['c', 'd', 'e', 'f'].map((n) => group(n))]);
  assert.equal(r.name, '2 sur 6 en retard');
  assert.deepEqual([plain(r.said.oldest), r.said.stopped, r.said.unread], ['1 h 00', '1 arrêté', undefined]);
  assert.match(plain(r.tiles.find((i) => i.id === 'stopped')!.bulle!), /200/);
});

test('a great reading rate is said in thousands', () => {
  const many = Array.from({ length: 12 }, (_, i): TopicReaderPlace => ({ group: `g${i}`, state: 'Stable', members: 1, rate: 3000, lag: i ? 0 : 900, ...(i ? {} : { behind: { lo: 600_000, age: 600_000 } }) }));
  const facts = readerFacts({ at: 1_798_114_267_000, live: true, items: many }, undefined);
  const said = topline({ facts, produced: 4508, words });
  const read = said.items.find((i) => i.id === 'read')!;
  assert.equal(read.valeur, '36 k msg/s');
  assert.ok(!read.libelle.includes('msg/s'), read.libelle);
});

test('members that were not read are not « none », and make the sum a minimum', () => {
  const blind = group('b', { state: '', members: 0, lag: 9 });
  assert.equal(readerFacts({ items: [blind] } as never, null as never, NOW as never)?.readers?.[0]?.kind === 'stopped', false);
  const of = (items: TopicReaderPlace[]) => { const i = head(items).tiles.find((x) => x.id === 'members')!; return [plain(String(i.valeur)), plain(String(i.libelle))]; };
  assert.deepEqual(of([group('a'), blind]), ['≥ 3 membres', 'dans 2 consumer groups']);
  assert.deepEqual(of([blind]), ['–', 'membres pas lus']);
  assert.deepEqual(of([group('a', { state: 'Empty', members: 0 })]), ['0 membre', 'dans 1 consumer group']);
});
