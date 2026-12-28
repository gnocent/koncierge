// The head of one connector: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { Connector, ConnectorDLQ } from '../src/lib/api/ecosystem.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { topline } = await import('../src/pages/connector/top.ts');

const words = { t: ((k: string) => k) as never, tn: ((k: string, n: number) => `${k} ${n}`) as never };
const flow = (rate: number | undefined, read_rate?: number) => [{ topic: 't', read: true, rate, sink: { read: true, lag: 93, read_rate, at: 1 } }];
const connector = (more: Partial<Connector>): Connector => ({ type: 'sink', state: 'RUNNING', behind_ms: 0, tasks: [{ id: 0, state: 'RUNNING' }], failures_7d: 0, flows: flow(964, 900), ...more }) as Connector;
const head = (more: Partial<Connector>) => topline({ connector: connector(more), now: 1_000_000, words });
const values = (more: Partial<Connector>) => head(more).items.map((i) => [i.id, i.valeur, i.niveau ?? null]);
const queue = (topic: string) => ({ topic, read: true, in_24h: 0, stale: false }) as ConnectorDLQ;

test('failed: the verdict says its task, nothing read is red, no queue is said', () => {
  const more = { tasks: [{ id: 0, state: 'RUNNING' }, { id: 1, state: 'FAILED', worker: 'connect-2:8083' }], failed_since: 1000, flows: flow(964, 0), dlq: queue('') };
  assert.deepEqual([head(more).verdict.niveau, head(more).verdict.nom, head(more).verdict.texte], ['bad', 'csheet.top.failedSince', 'csheet.top.taskOn']);
  assert.deepEqual(values(more).slice(3), [['rate', 'csheet.top.nothingRead', 'bad'], ['dlq', 'csheet.top.noQueue', null]]);
});

test('running, paused, stopped', () => {
  assert.equal(head({}).verdict.niveau, 'ok');
  assert.deepEqual(['PAUSED', 'STOPPED'].map((state) => head({ state }).verdict.nom), ['csheet.top.paused', 'csheet.top.stopped']);
});

test('a source has neither lag nor queue', () => {
  assert.deepEqual(head({ type: 'source', flows: flow(12) }).items.map((i) => i.id), ['tasks', 'failures', 'rate']);
});

test('a rate not known, a queue not read: a dash, never 0', () => {
  assert.deepEqual(values({ flows: [] }).slice(2), [['lag', '–', null], ['rate', '–', null], ['dlq', '–', null]]);
});

const { idle, nobodyReads, quietAdvice } = await import('../src/pages/connector/top.ts');
const { asOf } = await import('../src/pages/connector/past.ts');
const { dayEnd } = await import('../src/pages/connector/habit.ts');
const { lanesOf } = await import('../src/lib/connectHistory.ts');

test('running without a task that runs: never green', () => {
  const lost = { tasks: [{ id: 0, state: 'UNASSIGNED' }, { id: 1, state: 'UNASSIGNED' }] };
  assert.deepEqual([head(lost).verdict.niveau, head(lost).verdict.nom, head(lost).verdict.texte], ['warn', 'csheet.top.stalled', 'csheet.top.noWorker 2']);
  assert.deepEqual([head({ tasks: [] }).verdict.niveau, head({ tasks: [] }).verdict.texte], ['warn', 'csheet.top.noTask']);
  assert.equal(idle(connector({})), null);
  assert.equal(values(lost)[0][2], 'warn');
});

test('a sink whose lag is not served is not up to date', () => {
  const more = { sink: { read: true }, behind_ms: 0, flows: flow(12, 3) } as unknown as Partial<Connector>;
  const lag = head(more).items[2];
  assert.deepEqual([lag.valeur, lag.libelle], ['–', 'csheet.top.lagUnknown']);
});

test('a running sink that is late, or whose lag is not read, is not green', () => {
  const said = (more: Partial<Connector>) => { const v = head(more).verdict; return [v.niveau, v.nom, v.texte, quietAdvice(connector(more))]; };
  assert.deepEqual(said({ behind_ms: 400_000 }), ['bad', 'csheet.top.late', 'csheet.top.oldest', 'csheet.side.late']);
  assert.deepEqual(said({ behind_ms: 90_000 }).slice(0, 2), ['warn', 'csheet.top.late']);
  assert.deepEqual(said({ flows: [] }), ['note', 'csheet.top.running', 'csheet.top.lagUnread', 'csheet.side.lagUnread']);
  assert.deepEqual(said({ behind_ms: 0 }), ['ok', 'csheet.top.running', 'csheet.top.noFailure', 'csheet.side.nothing']);
  // A source reads nothing in Kafka: it has no lag to miss.
  assert.deepEqual(said({ type: 'source', flows: flow(12) }).slice(0, 2), ['ok', 'csheet.top.running']);
});

test('unread messages whose age is not measured: never green', () => {
  const v = head({ behind_ms: undefined }).verdict;
  assert.deepEqual([v.niveau, v.texte, quietAdvice(connector({ behind_ms: undefined }))], ['note', 'csheet.top.ageUnread', 'csheet.side.ageUnread']);
  // Nothing waits: there is no age to miss.
  const none = [{ topic: 't', read: true, rate: 1, sink: { read: true, lag: 0, at: 1 } }];
  assert.equal(head({ behind_ms: undefined, flows: none }).verdict.niveau, 'ok');
});

test('a dash says what is missing', () => {
  const said = (more: Partial<Connector>, past = false) => topline({ connector: connector(more), now: 1_000_000, past, words }).items.filter((i) => i.indisponible).map((i) => [i.id, i.libelle]);
  assert.deepEqual(said({ flows: [], tasks: [] }, true), [['tasks', 'csheet.top.tasksUnknown'], ['failures', 'csheet.top.failuresUnknown'], ['lag', 'csheet.top.lagUnknown'], ['rate', 'csheet.top.readUnknown'], ['dlq', 'csheet.top.queueUnread']]);
  assert.deepEqual(said({ type: 'source', flows: [] }), [['rate', 'csheet.top.rateUnknown']]);
  // A list without any task is read: there is none.
  assert.deepEqual(said({ type: 'source', tasks: [], flows: flow(12) }), [['tasks', 'csheet.top.noTask']]);
});

test('Connect does not answer: the green goes, the rest stays', () => {
  const v = topline({ connector: connector({}), now: 1_000_000, read: 999_000, words }).verdict;
  assert.deepEqual([v.niveau, v.nom], ['note', 'csheet.top.lastRead']);
  assert.equal(topline({ connector: connector({ state: 'PAUSED' }), now: 1_000_000, read: 999_000, words }).verdict.niveau, 'warn');
});

test('at a past date the state comes from the history, the rest is a dash', () => {
  const to = 1_000_000;
  const seg = (state: string) => [{ from: 0, to, cls: 'state', state }];
  const today = { state: 'FAILED', trace: 'x', failures_7d: 3, behind_ms: 5, tasks: [{ id: 0, state: 'FAILED' }] } as Partial<Connector>;
  const then = asOf(connector(today), [{ id: 'connector', segs: seg('RUNNING') }, { id: 't0', task: 0, segs: seg('RUNNING') }] as never, to);
  assert.deepEqual([then.state, then.tasks.map((x) => x.state), then.trace, then.flows, then.sink], ['RUNNING', ['RUNNING'], undefined, [], undefined]);
  const h = topline({ connector: then, now: to / 1000, past: true, words });
  assert.equal(h.verdict.niveau, 'ok');
  assert.deepEqual(h.items.slice(1).map((i) => i.valeur), ['–', '–', '–', '–']);
  const none = topline({ connector: asOf(connector(today), [], to), now: to / 1000, past: true, words });
  assert.deepEqual([none.verdict.niveau, none.verdict.nom, none.items[0].valeur], ['note', 'csheet.top.unknown', '–']);
});

test('a past date: the connector keeps its own state, and the tasks retired before it are gone', () => {
  const to = 1_000_000;
  const task = (id: number, state: string) => ({ id, state });
  const segments = [
    { kind: 'state', from: 0, to: 500_000, state: 'RUNNING', tasks: [task(0, 'RUNNING'), task(1, 'RUNNING')] },
    { kind: 'state', from: 500_000, to, state: 'RUNNING', tasks: [task(0, 'FAILED')] },
  ];
  const then = asOf(connector({}), lanesOf({ segments } as never, 0, to), to);
  assert.deepEqual([then.state, then.tasks.map((x) => [x.id, x.state]), then.task_states?.FAILED], ['RUNNING', [[0, 'FAILED']], 1]);
});

test('a day of failures opens the journal at its end, or now', () => {
  assert.equal(dayEnd(0, 500_000_000), 86_399_999);
  assert.equal(dayEnd(0, 1000), 1000);
});

test('a source that runs and that nobody reads says so; a topic not known to be unread does not', () => {
  const topics = (...unread: (true | undefined)[]) => ({ type: 'source' as const, flows: unread.map((no_reader, i) => ({ topic: `t${i}`, read: true, rate: 1, no_reader })) });
  assert.equal(quietAdvice(connector(topics(true))), 'csheet.side.nobodyReads');
  assert.deepEqual(nobodyReads(connector(topics(true, undefined, true))), ['t0', 't2']);
  assert.equal(quietAdvice(connector(topics(undefined))), 'csheet.side.nothing');
  assert.equal(quietAdvice(connector({ ...topics(true), state: 'PAUSED' })), 'csheet.side.resume');
  assert.equal(head(topics(true)).verdict.niveau, 'ok');
});
