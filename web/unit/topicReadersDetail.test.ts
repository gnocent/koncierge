// The right column of the Consumers tab of a topic: what it says of the reader chosen, and of a topic nobody reads.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { exportRows, keptDetail, readerDetail } = await import('../src/pages/topic/readers/detail.ts');
const { readerFacts } = await import('../src/pages/topic/readers/facts.ts');
const { readerRows } = await import('../src/pages/topic/readers/table.ts');
const { fr } = await import('../src/lib/i18n/topicReaders.ts');

const catalogue = fr as Record<string, string>;
const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? `?${key}`);
const tn = (key: string, n: number) => t(`${key}.${n > 1 ? 'other' : 'one'}`, { n });
const AT = 1_798_114_200_000;
const words = { t, tn } as never;
const facts = (...items: object[]) => readerFacts({ at: AT, live: true, produced: 40, partitions: [0], items } as never, undefined);
const late = {
  group: 'fraud', state: 'Stable', health: 'bad', members: 3, hosts: 2, rate: 28, lag: 500, gap_ms: 17_000, other_topics: 1,
  behind: { age: 3_400_000 }, catchup: { state: 'never', net_rate: 11.7, since: AT - 7_200_000 }, positions: { age_s: [3400], lag: [500] },
  retention_left: { ms: 600_000_000 },
};
const by = (rows: { label: string; value: string; tone?: string }[], label: string) => rows.find((r) => r.label === t(label));

test('a reader behind says where it is, what it did not read and what it lacks', () => {
  const [g] = facts(late).readers;
  const { rows, lostFrom } = readerDetail(g, { at: AT / 1000, endless: false, words });
  assert.notEqual(by(rows, 'tread.side.at')!.value, t('tread.now'));
  assert.equal(by(rows, 'tread.side.at')!.tone, 'bad');
  assert.ok(by(rows, 'tread.side.falling')!.value.includes('msg/s'));
  assert.equal(by(rows, 'tread.side.kafka')!.value, 'Stable');
  assert.equal(by(rows, 'tread.side.erased'), undefined);
  assert.equal(lostFrom, undefined);
});

test('lost messages are said, with when the first one was, only when served', () => {
  const lost = { ...late, lost_messages: 100, retention_left: { lost: true, lost_from: AT - 3_600_000 } };
  const said = readerDetail(facts(lost).readers[0], { at: AT / 1000, endless: false, words });
  assert.equal(by(said.rows, 'tread.side.erased')!.tone, 'bad');
  assert.equal(by(said.rows, 'tread.side.readable')!.value, '400');
  assert.equal(by(said.rows, 'tread.col.left')!.value, t('tread.left.late'));
  assert.ok(said.lostFrom);
});

test('what is not measured is a dash, never up to date nor 0', () => {
  const { rows } = readerDetail(facts({ group: 'x', state: 'Stable', health: 'ok', members: 1, rate: 0, rate_unknown: true }).readers[0], { at: AT / 1000, endless: false, words });
  for (const l of ['tread.side.at', 'tread.col.lag', 'tread.col.gap']) assert.equal(by(rows, l)!.value, '–');
});

test('a topic nobody reads says what it keeps', () => {
  const rows = keptDetail({ messages: 18_000_000, copy: undefined, copies: 3, partitions: 12, policy: 'compact', team: undefined, words });
  assert.equal(by(rows, 'tread.side.perCopy')!.value, '–');
  assert.equal(by(rows, 'tread.side.cleanup')!.value, t('tread.side.compacted'));
});

test('the export holds one row a filtered reader, the units in the names', () => {
  const f = facts(late, { group: 'ok', state: 'Stable', health: 'ok', members: 1, rate: 40, lag: 0 });
  const out = exportRows(readerRows({ facts: f, produced: 40, q: 'fra' }), f, words);
  assert.equal(out.length, 1);
  assert.equal(out[0].consumer_group, 'fraud');
  assert.equal(out[0].oldest_unread_seconds, 3400);
  assert.equal(out[0].between_partitions_seconds, 17);
});

const { ageSay } = await import('../src/pages/topic/readers/say.ts');

test('the age says what it is and when that message was written, nothing for a reader up to date', () => {
  const [g] = facts(late).readers;
  const [fine] = facts({ group: 'fine', state: 'Stable', members: 1, rate: 1, lag: 0 }).readers;
  assert.ok(ageSay(g, AT / 1000, words)!.startsWith('plus ancien message non lu\nécrit : '));
  assert.ok(ageSay({ ...g, atLeast: true }, AT / 1000, words)!.includes('écrit avant : '));
  assert.equal(ageSay(fine, AT / 1000, words), undefined);
});
