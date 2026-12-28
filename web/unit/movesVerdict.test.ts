// The answer at the head of the Reassignments screen, one case after the other: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { MoveJob, MoveProgress, MoveReceiver, MoveRow } from '../src/lib/api/actions.ts';
import type { Input } from '../src/pages/moves/verdict.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { modelOf, plannedOf, cancelledAt } = await import('../src/pages/moves/model.ts');
const { answer, idle } = await import('../src/pages/moves/verdict.ts');
const screen = await import('../src/lib/i18n/movesScreen.ts');
const moves = await import('../src/lib/i18n/moves.ts');

const catalogue = { ...moves.fr, ...screen.fr } as Record<string, string>;
const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? `?${key}`);
const words = { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { n, ...vars }) } as never;

const H = 3_600_000;
const AT = 10 * H;
const rec = (broker: number, o: Partial<MoveReceiver> = {}): MoveReceiver => ({ broker, host: `h${broker}`, rack: 'a', partitions: 1, moving: 1, pending: 0, done: 0, failed: 0, total_bytes: 100, copied_bytes: 40, fresh: false, lost: false, ...o });
const eta = (o: object = {}) => ({ state: 'running' as const, rate: 2048, rate_per_receiver: 2048, receivers: 1, window_s: 900, end_ms: AT + H, ...o });
interface O { job?: Partial<MoveJob>; progress?: Partial<MoveProgress>; rows?: MoveRow[]; input?: Partial<Input> }
function say(o: O = {}) {
  const rows: MoveRow[] = o.rows ?? [{ t: 't', p: 0, before: [1], after: [2], bytes: 100, copied: 40, state: 'moving' }];
  const progress: MoveProgress = { copied: 40, to_copy: 100, bytes_known: true, throttle: 0, samples: [], eta: eta(), receivers: [rec(2, { end_ms: AT + H })], ...o.progress };
  const job = { id: 1, state: 'running', created: AT - H, ...o.job } as MoveJob;
  const a = answer({ words, job, progress, model: modelOf(rows, progress, job), ...o.input });
  const said = [a.pill.texte, a.verdict.nom, a.verdict.texte, a.advice, ...a.items.flatMap((i) => [i.valeur, i.libelle])].join(' | ');
  assert.ok(!said.includes('?movesp') && !said.includes('?move.') && !said.includes('{'), said);
  return { ...a, said, tile: (id: string) => a.items.find((i) => i.id === id) };
}

test('under way: the end, or at the earliest with the brokers that wait', () => {
  const a = say();
  assert.deepEqual([a.kind, a.verdict.nom, a.verdict.texte, a.tile('end')?.valeur], ['running', 'Fini vers 11:00', '40 % copiés, lancé à 09:00', '11:00']);
  const w = say({ progress: { eta: eta({ at_least: true }), receivers: [rec(2, { end_ms: AT + H }), rec(3, { state: 'waiting', moving: 0, pending: 2 })] } });
  assert.equal(w.verdict.nom, 'Fini au plus tôt vers 11:00');
  assert.ok(w.verdict.texte.endsWith('1 broker attend son tour'), w.verdict.texte);
});

test('what is not measured is a dash, and an unknown end is not written', () => {
  const a = say({ progress: { bytes_known: false, eta: eta({ state: 'measuring', rate: 0, end_ms: undefined }), receivers: [] } });
  assert.equal(a.kind, 'measuring');
  for (const id of ['left', 'rate', 'end']) assert.deepEqual([a.tile(id)?.valeur, a.tile(id)?.indisponible], ['—', true], id);
  assert.ok(!a.said.includes('11:00'));
});

test('the first case that applies: unreadable, silent, paused, stalled, failures, slow machine, throttle', () => {
  const failedRow: MoveRow = { t: 't', p: 1, before: [1], after: [2], bytes: 100, state: 'failed' };
  const all = { faster: { rate: 25 * 2 ** 20, broker: 2, end_ms: AT + H / 2 }, slow_host: { host: 'h9', brokers: [9, 10], rate: 1024 } };
  assert.equal(say({ input: { unreadable: { since: AT } }, job: { state: 'paused' } }).kind, 'unreadable');
  const silent = say({ input: { silentSince: AT }, job: { state: 'paused' } });
  assert.deepEqual([silent.kind, silent.tile('rate'), silent.tile('end')?.indisponible], ['silent', undefined, true]);
  const paused = say({ job: { state: 'paused', reason: 'broker_lost:12' }, progress: { ...all, pause: { now: 'broker_lost' } } });
  assert.deepEqual([paused.kind, paused.verdict.nom], ['paused', 'En pause : le broker 12 est perdu']);
  assert.ok(paused.advice!.startsWith('Redémarrer le broker 12'));
  assert.ok(say({ job: { state: 'paused', reason: 'under_min_isr:3' }, progress: { pause: { healthy_since: AT } } }).advice!.startsWith('Reprendre'));
  const stalled = say({ progress: { ...all, eta: eta({ state: 'stalled', rate: 0, end_ms: undefined }), samples: [1, 2, 3].map((i) => ({ at: AT + i * 60_000, copied: 40, running: true, receivers: 1, rate: 0 })) }, rows: [failedRow, { t: 't', p: 0, before: [1], after: [2], bytes: 100, copied: 40, state: 'moving' }] });
  assert.deepEqual([stalled.kind, stalled.verdict.nom, stalled.advice], ['stalled', 'Plus rien n’est copié depuis 10:01', 'Regarder le broker 2 : toutes les copies en route vont vers lui.']);
  assert.equal(say({ progress: all, rows: [failedRow] }).kind, 'failed');
  // Failures do not hide the machine that holds the end.
  const both = say({ progress: all, rows: [failedRow] });
  assert.deepEqual([both.verdict.nom, both.pill.texte, both.advice?.startsWith('Regarder la machine h9'), both.tile('failed')?.niveau], ['Fini vers 11:00, retenu par h9', 'Retenue par h9', true, 'bad']);
  const slow = say({ progress: all });
  assert.deepEqual([slow.kind, slow.verdict.nom], ['slow', 'Fini vers 11:00, retenu par h9']);
  const capped = say({ progress: { faster: all.faster } });
  assert.equal(capped.advice, 'Relever le plafond à 25 Mio/s : le broker 2, le dernier, finirait au plus tôt à 10:30 au lieu de 11:00.');
  assert.equal(say({ progress: { receivers: [rec(2, { end_ms: AT + H, pace: 'capped' })] } }).advice, 'Rien : attendre.');
});

test('over, before a silent cluster: what it did, and the broker that can be stopped', () => {
  const job = { state: 'done' as const, ended: AT + H, actor: 'ana', bytes: { done: 100 } };
  const a = say({ job, input: { silentSince: AT, drained: { broker: 7, left: 0 } } });
  assert.deepEqual([a.kind, a.verdict.texte, a.tile('copied')?.valeur !== '—'], ['over', 'broker 7 peut être arrêté', true]);
  assert.ok(a.verdict.nom.startsWith('Fini à 11:00, en '), a.verdict.nom);
  assert.equal(say({ job, input: { drained: { broker: 7, left: 2 } } }).advice, 'Vider à nouveau le broker 7 : 2 réplicas y restent.');
  assert.ok(say({ job, input: { drained: { broker: 7, left: null } } }).verdict.texte.endsWith('par ana'));
});

test('a pause for a reason the screen does not know is said as it is', () => {
  assert.equal(say({ job: { state: 'paused', reason: 'new_cause' } }).verdict.nom, 'En pause : new_cause');
});

test('leaders: after the pause, no speed and no end', () => {
  const job = { kind: 'placement.leaders' };
  assert.equal(say({ job: { ...job, state: 'paused' } }).kind, 'paused');
  const a = say({ job });
  assert.deepEqual([a.kind, a.items.length], ['leaders', 0]);
});

function rest(o: object | null, more: object = {}) {
  const outside = o && { moves_at: AT, move_partitions: 0, move_topics: 0, moves: [], throttle_topics: 0, throttle_replicas: 0, topics: [], brokers: [], ...o };
  const a = idle({ words, outside, ...more });
  const said = [a.pill.texte, a.verdict.nom, a.verdict.texte, a.advice, ...a.items.flatMap((i) => [i.valeur, i.libelle])].join(' | ');
  assert.ok(!said.includes('?movesp') && !said.includes('{'), said);
  return { ...a, tile: (id: string) => a.items.find((i) => i.id === id) };
}

test('no job under way: never « nothing moves » without a reading', () => {
  assert.equal(rest(null).kind, 'unreadable');
  assert.equal(rest({ moves_unread: true }).kind, 'unreadable');
});

test('outside Koncierge: without its start date, no share and no arrivals', () => {
  const receivers = [rec(2, { rate: 1024, end_ms: AT + H })];
  const a = rest({ move_partitions: 3, receivers, arrived: 1 });
  assert.deepEqual([a.kind, a.verdict.texte, a.tile('parts')?.valeur, a.tile('end')?.valeur], ['outside', '', '3', '11:00']);
  const since = rest({ move_partitions: 3, receivers, since_ms: AT, arrived: 1, arrivals: [{ topic: 't', partition: 0, from: [1], to: [2], size: 100 }] });
  assert.deepEqual([since.verdict.texte, since.tile('parts')?.valeur], ['70 % copiés, vu dès 10:00', '1 sur 4']);
});

test('a throttle left, then rest with an advice only when the brokers are read', () => {
  const t = rest({ throttle_topics: 2, brokers: [{ id: 9, follower: 2048 }] });
  assert.deepEqual([t.kind, t.verdict.texte], ['throttle', '2 Kio/s sur 1 broker et sur 2 topics']);
  assert.deepEqual([rest({}).kind, rest({}).advice], ['rest', null]);
  assert.equal(rest({}, { lot: { brokers: [{ id: 7, state: 'empty' }], odd: [] } }).advice, 'Rééquilibrer : le broker 7 ne porte aucune partition.');
  assert.equal(rest({}, { lot: { brokers: [], odd: [] } }).advice, 'Rien. Les brokers portent des parts voisines.');
  // Emptied on purpose: neither as empty nor as apart.
  assert.equal(rest({}, { lot: { brokers: [{ id: 7, state: 'empty', drained_at: 1 }], odd: [7] } }).advice, 'Rien. Les brokers portent des parts voisines.');
  // Several stand out: the one that the physical view names, not the first number.
  const two = { brokers: [{ id: 2, state: 'ok' }, { id: 3, state: 'ok' }], odd: [2, 3] };
  assert.equal(rest({}, { lot: { ...two, worst: { id: 3, measure: 'bytes_in' } } }).advice, 'Rééquilibrer : le broker 3 est hors du lot.');
  assert.equal(rest({}, { lot: two }).advice, 'Rééquilibrer : le broker 2 est hors du lot.');
});

const DAY = 24 * H;
const counts = (o: object = {}) => ({ pending: 0, moving: 0, done: 0, failed: 0, cancelled: 0, ...o });

test('an hour of another day says its day, and a range a day wide stays', () => {
  const a = say({ input: { now: AT }, progress: { eta: eta({ end_ms: AT + DAY, end_low_ms: AT + DAY, end_high_ms: AT + 2 * DAY }) } });
  assert.equal(a.tile('end')?.valeur, '02/01 10:00');
  assert.equal(a.tile('end')?.libelle, 'fin, entre 02/01 10:00 et 03/01 10:00');
});

test('a job being cancelled has no end, no speed and no advice to raise the throttle', () => {
  const a = say({ job: { state: 'cancelling' }, progress: { faster: { rate: 25 * 2 ** 20, broker: 2, end_ms: AT + H / 2 } } });
  assert.deepEqual([a.kind, a.tile('rate'), a.tile('end')?.indisponible], ['cancelling', undefined, true]);
  assert.ok(!a.said.includes('11:00') && !a.said.includes('plafond'), a.said);
});

test('a finished job: the share is of all that was planned, a receiver left short is cancelled', () => {
  const m = modelOf([], { copied: 40, to_copy: 40, bytes_known: true, throttle: 0, samples: [] });
  const job = { state: 'cancelled', bytes: { done: 40, cancelled: 50, failed: 10 } } as unknown as MoveJob;
  assert.equal(plannedOf(m, job), 100);
  assert.equal(cancelledAt(job, rec(2, { partitions: 3, done: 1, failed: 1 })), true);
  assert.equal(cancelledAt(job, rec(2, { partitions: 2, done: 1, failed: 1 })), false);
  assert.equal(cancelledAt({ ...job, state: 'running' }, rec(2, { partitions: 3 })), false);
});

test('leaders alone: the elections are counted, and a finished job speaks of leaders, not of bytes nor of a retry', () => {
  const job = { kind: 'placement.leaders', counts: counts({ failed: 3 }), elections: { done: 37, failed: 3 } } as Partial<MoveJob>;
  const failedRows: MoveRow[] = [0, 1, 2].map((p) => ({ t: 't', p, before: [1, 2], after: [2, 1], bytes: 0, state: 'failed' }));
  const run = say({ job: { ...job, state: 'running' }, rows: failedRows });
  assert.equal(run.verdict.nom, '37 leaders sur 40 ont changé de broker');
  const over = say({ job: { ...job, state: 'done', ended: AT }, rows: failedRows, progress: { copied: 0, to_copy: 0 } });
  assert.deepEqual([over.tile('parts')?.valeur, over.tile('copied'), over.tile('rate')], ['37 sur 40', undefined, undefined]);
  assert.ok(!over.said.includes('Relancer') && !over.said.includes('partitions arrivées'), over.said);
});

test('rows cut by the server: the head counts from the job, and says how many are drawn', () => {
  const job = { counts: counts({ done: 24_000, failed: 1, moving: 999 }) } as Partial<MoveJob>;
  const a = say({ job });
  assert.deepEqual([a.kind, a.tile('parts')?.valeur, a.tile('failed')?.valeur], ['failed', '24000 sur 25000', '1']);
  const m = modelOf([{ t: 't', p: 0, before: [1], after: [2], bytes: 100, state: 'done' }], undefined, { ...job, state: 'running' } as MoveJob);
  assert.deepEqual([m.partitions, m.drawn], [25_000, 1]);
});

test('at rest, a cluster not read for over five minutes advises nothing', () => {
  const outside = { moves_at: AT, move_partitions: 0, throttle_topics: 0, brokers: [] } as never;
  const a = idle({ words, outside, now: AT + 2 * H });
  assert.deepEqual([a.kind, a.verdict.nom, a.advice, a.items.length], ['silent', 'Plus de lecture depuis 10:00', null, 0]);
  assert.equal(idle({ words, outside, now: AT + 60_000 }).kind, 'rest');
});

test('a health pause waits for the health to hold, not for one good observation', () => {
  const a = say({ job: { state: 'paused', reason: 'broker_lost:12' }, progress: { pause: { now: '' } } });
  assert.ok(!a.advice!.startsWith('Reprendre') && !a.advice!.startsWith('Redémarrer'), a.advice!);
});

test('the advice of a pause follows what holds the job now, not why it began', () => {
  const advice = (reason: string, now: string) => say({ job: { state: 'paused', reason }, progress: { pause: { now } as never } }).advice;
  assert.equal(advice('broker_lost:12', 'under_min_isr'), catalogue['movesp.advice.underMin']);
  assert.equal(advice('broker_lost:12', 'health_unknown'), catalogue['movesp.advice.healthUnknown']);
  assert.equal(advice('under_min_isr:3', 'broker_lost'), catalogue['movesp.advice.lostAgain']);
  assert.ok(advice('broker_lost:12', 'broker_lost')!.includes('12'));
});

test('the level of a case: a job that does not move is bad, a pause or a cap is to watch, a lost broker in a pause is bad', () => {
  const level = (o: O) => say(o).verdict.niveau;
  assert.equal(level({ progress: { eta: eta({ state: 'stalled', rate: 0, end_ms: undefined }), samples: [] } }), 'bad');
  assert.equal(level({ job: { state: 'paused', reason: 'operator' } }), 'warn');
  assert.equal(level({ job: { state: 'paused', reason: 'broker_lost:12' } }), 'bad');
  assert.equal(level({ progress: { receivers: [rec(2, { end_ms: AT + H, pace: 'capped' })] } }), 'warn');
  assert.equal(level({ input: { silentSince: AT } }), 'warn');
});

test('what the measure lacks is said: readings, sizes, a silent broker, the last hour, a zero that is measured', () => {
  const measuring = say({ progress: { samples: [1, 2].map((i) => ({ at: AT + i, copied: 0, running: true, receivers: 1, rate: 0 })), eta: eta({ state: 'measuring', rate: 0, end_ms: undefined }) } });
  assert.equal(measuring.tile('rate')?.bulle, 'Débit pas encore mesuré, 2 relevés sur 3');
  const sizes = say({ progress: { bytes_known: false, eta: eta({ state: 'bytes_unknown', rate: 0 }) } });
  assert.ok(sizes.tile('rate')?.bulle?.startsWith('Tailles non lues (droit Describe'));
  assert.equal(sizes.tile('end')?.bulle, 'Fin moins précise : elle suit les partitions finies');
  const partial = say({ progress: { eta: eta({ state: 'partial', rate: 0, end_ms: undefined, muted: [7] }) } });
  assert.equal(partial.tile('rate')?.bulle, 'mesure partielle : broker 7 muet');
  assert.ok(partial.verdict.texte.endsWith('mesure partielle : broker 7 muet'), partial.verdict.texte);
  assert.ok(say({ progress: { eta: eta({ hour_low: 1024, hour_high: 2048 }) } }).tile('rate')?.bulle?.startsWith('sur la dernière heure : '));
  assert.equal(say({ progress: { eta: eta({ state: 'stalled', rate: 0, end_ms: undefined }) } }).tile('rate')?.indisponible, undefined);
});

test('what is left says what is missing, which is not always the sizes', () => {
  assert.equal(rest({ move_partitions: 2 }).tile('left')?.bulle, 'Progression pas encore lue');
  assert.equal(rest({ move_partitions: 2, receivers: [rec(2, { copied_at_least: true })] }).tile('left')?.bulle, 'Octets copiés pas lus pour toutes les copies');
});

test('the range of the last hour is one of a receiving broker, not of the total', () => {
  assert.ok(say({ progress: { eta: eta({ hour_low: 1024, hour_high: 2048 }) } }).tile('rate')?.bulle?.endsWith('par broker qui reçoit'));
});

test('a pause is dated by the readings, not by the last setting changed', () => {
  const at = (min: number, running: boolean) => ({ at: AT - H + min * 60_000, copied: 40, running, receivers: 1, rate: 0 });
  const bubble = (samples: ReturnType<typeof at>[]) => say({ job: { state: 'paused', updated: AT }, progress: { samples } }).tile('end')?.bulle;
  assert.ok(bubble([at(0, true), at(10, true), at(11, false), at(20, false)])?.endsWith('en pause depuis 09:10'));
  assert.ok(!bubble([at(0, true)])?.includes('en pause depuis'));
});
