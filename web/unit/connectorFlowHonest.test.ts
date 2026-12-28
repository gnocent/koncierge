// What the Flow tab of a connector may not say of what it does not know: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { Connector, ConnectorReader } from '../src/lib/api/ecosystem.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { flowTop } = await import('../src/pages/connector/flow/top.ts');
const { allJudged, laneOf } = await import('../src/pages/connector/flow/facts.ts');
const { chosenOf, crowdOf, foldReaders, rowsOf } = await import('../src/pages/connector/flow/table.ts');
const say = await import('../src/pages/connector/flow/say.ts');
const flowWords = await import('../src/lib/i18n/connectorFlow.ts');
const sheetWords = await import('../src/lib/i18n/connectorSheet.ts');

const all: Record<string, string> = { ...sheetWords.fr, ...flowWords.fr };
const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), all[key] ?? `?${key}`);
const words = { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { n, ...vars }) } as never;

const reader = (group: string, more: Partial<ConnectorReader> = {}) => ({ group, health: 'ok', rate: 5, lag: 0, ...more }) as ConnectorReader;
const flow = (topic: string, more: object = {}) => ({ topic, read: true, rate: 100, sink: { read: true, lag: 0, read_rate: 90, at: 1 }, ...more });
const connector = (more: object = {}) => ({ type: 'sink', state: 'RUNNING', behind_ms: 0, at: 5_000_000, outside: { system: 's3' }, sink: { read: true, group: 'connect-c', lag: 0 }, tasks: [{ id: 0, state: 'RUNNING' }], failures_7d: 0, flows: [flow('a')], ...more }) as unknown as Connector;
const source = (...flows: object[]) => connector({ type: 'source', sink: undefined, behind_ms: undefined, flows: flows.map((f, i) => ({ topic: `t${i}`, read: true, rate: 5, ...f })) });
const top = (c: Connector) => flowTop({ connector: c, now: 9000, words });

test('a source is green only when every topic has a reader and all of them are judged', () => {
  const g = reader('g');
  assert.equal(top(source({ readers: [g], readers_total: 1 })).verdict.niveau, 'ok');
  for (const more of [{ readers: [g, reader('h', { health: undefined })], readers_total: 2 }, { readers: [g], readers_total: 3 }, { readers: [g], readers_total: 1, readers_partial: true }]) {
    assert.equal(top(source(more)).verdict.niveau, 'note');
    assert.equal(allJudged(source(more)), false);
  }
  const late = top(source({ readers: [reader('g', { health: 'warn' })], readers_partial: true }));
  assert.match(late.verdict.nom, /^au moins 1 lecteur/);
});

test('a speed of its own that was not read is not that of the diagnosis; a reader judged ok is never blocked', () => {
  const [own] = rowsOf(connector({ flows: [flow('a', { sink: { read: false, at: 0 }, readers: [reader('connect-c', { own: true, rate: 7 })] })] }));
  assert.equal(own.read, null);
  assert.equal(rowsOf(source({ readers: [reader('g', { rate: undefined })] }))[0].read, null);
  assert.equal(laneOf({ unread: 9, oldest: 1000, read: 0, health: 'ok' }, 1000).state, 'read');
  assert.equal(laneOf({ unread: 9, oldest: 1000, read: 0 }, 1000).state, 'waiting');
});

test('a fold is up to date only when all are sent and judged; a stopped reader leaves it', () => {
  const rows = (...more: Partial<ConnectorReader>[]) => rowsOf(source({ readers: more.map((m, i) => reader(`g${i}`, m)) }));
  const stoppedOne = { health: undefined, rate: 0, lag: 9 };
  const out = foldReaders(rows({}, {}, {}, {}, stoppedOne), 3, 5, false);
  assert.deepEqual([out.shown[0].group, out.late, out.upToDate], ['g4', 0, true]);
  assert.equal(say.foldSaid(out, words), 'et 2 autres, à jour');
  assert.equal(say.foldSaid(foldReaders(rows({}, {}, {}, {}), 3, 30, false), words), 'et 27 autres');
  assert.equal(say.foldSaid(foldReaders(rows({}, {}, {}, {}), 3, 4, true), words), 'et au moins 1 autre');
  assert.equal(say.foldSaid(foldReaders(rows({}, {}, {}, { health: undefined, lag: undefined }), 3, 4, false), words), 'et 1 autre');
  assert.equal(say.foldSaid(foldReaders(rows(stoppedOne, stoppedOne, stoppedOne, stoppedOne), 3, 4, false), words), 'et 1 autre, dont 1 en retard');
});

test('an open bound is kept and said, the date of a loss from the reading', () => {
  const [own] = rowsOf(connector({ behind_ms: 90_000, flows: [flow('a', { readers: [reader('connect-c', { own: true, lag: 4, behind: { lo: 90_000, open: true }, loss: { ms: 1000, open: true } })] })] }));
  assert.equal(own.oldestOpen, true);
  assert.equal(say.delayWord(own, words), 'au moins 1 min');
  assert.equal(say.lossDate(own.loss!, 86_400, words), 'au plus tard le 02/01');
  const bulle = top(connector({ at: 86_400_000, first_loss: { ms: 1000 } })).items[1].bulle!;
  assert.match(bulle, /02\/01/);
});

test('« receives nothing » needs every speed; a partial sum is « at least »', () => {
  const none = { read: true, lag: 10, read_rate: 0, at: 1 };
  const c = connector({ behind_ms: 90_000, sink: { read: true, lag: 10 }, flows: [flow('a', { sink: none }), flow('b', { sink: { read: false, at: 0 } })] });
  assert.doesNotMatch(top(c).verdict.nom, /ne reçoit rien/);
  assert.equal(top(c).items[2].valeur, '–');
  const half = top(connector({ flows: [flow('a'), flow('b', { rate: undefined, sink: { read: false, at: 0 } })] })).items[2];
  assert.match(half.valeur, /^≥ 90/);
  assert.match(half.libelle, /≥ 100/);
  const d = crowdOf(connector({ flows: [flow('a', { sink: none }), flow('b', { rate: undefined, sink: { read: false, at: 0 } })] }), 9);
  assert.deepEqual([d.read, d.readPartial, d.made, d.madePartial], [null, true, 100, true]);
});

test('nothing received since the failure; else the oldest waits since', () => {
  const own = { oldest: 2_460_000, oldestOpen: false };
  assert.deepEqual(say.nothingLines(connector(), own, words), ['ne reçoit rien', 'le plus ancien attend', 'depuis 41 min']);
  assert.deepEqual(say.nothingLines(connector({ failed_since: 0 }), own, words), ['ne reçoit rien', 'depuis le 01/01']);
});

test('« receives everything » only without rejects; they come back to the banner', () => {
  const q = (more: object) => top(connector({ dlq: { topic: 'dlq', read: true, in_24h: 0, ...more } }));
  assert.equal(q({}).verdict.nom, 'Amazon S3 reçoit tout');
  const some = q({ in_24h: 3 });
  assert.deepEqual([some.verdict.niveau, some.verdict.nom], ['warn', 'Il lit tout, 3 messages rejetés']);
  assert.equal(some.items.at(-1)!.id, 'dlq');
  assert.equal(q({ read: false }).verdict.niveau, 'note');
});

test('the folded topics of a crowd can be chosen', () => {
  const flows = Array.from({ length: 11 }, (_, i) => flow(`c${String(i).padStart(2, '0')}`));
  assert.deepEqual(chosenOf(connector({ flows }), '+rest'), { rest: ['c09', 'c10'] });
});
