// The disks of a host and the verdict and figures of its Health tab, one case after the other: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { mock, test } from 'node:test';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
// The thresholds of the load live in a module of runes, which node does not run.
const LOAD = "data:text/javascript,export const LOAD_THRESHOLDS = { warn: 0.7, bad: 0.85, inclusive: true };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    if (specifier.endsWith('/brokerHealth.svelte.ts')) return { url: LOAD, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { facts } = await import('../src/pages/health/machine/facts.ts');
const { hotKey, inUnit, layers, mirror, passes } = await import('../src/pages/health/machine/lanes.ts');
const { topline } = await import('../src/pages/health/machine/top.ts');
const peakModule = await import('../src/pages/health/machine/isrPeak.ts');
const { blind, readingFailed } = await import('../src/pages/health/served.ts');
const { fr } = await import('../src/lib/i18n/health.ts');
type Input = Parameters<typeof facts>[0];

const catalogue = fr as Record<string, string>;
const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? `?${key}`);
const words = { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { ...vars, n }) } as never;
const plain = (v: unknown) => String(v).replace(/\s/g, ' ');

const NOW = Date.UTC(2026, 11, 23, 12);
mock.timers.enable({ apis: ['Date'], now: NOW }); // a date of another year than the clock's is written with its year
const DAY = 86_400_000;
const grid = (rows: Record<string, (number | null)[]>, hot: Record<string, object> = {}) => ({
  kind: 'host_metric', from: NOW / 1000 - 4 * 3600, step: 3600, cols: 4, speed: false,
  rows: Object.entries(rows).map(([key, cells]) => ({ key, cells, hot: hot[key] })),
}) as never;
const dir = (broker: number, path: string, used: number) => ({ broker, dir: path, total: 1000, usable: 1000 * (1 - used) });

interface O { used?: number[]; cpu?: (number | null)[]; cpuNow?: number; cpuHot?: { from: number; to?: number; peak: number }; state?: object; metrics?: null; disks?: object[]; at?: number; out?: null }
function input(o: O = {}): Input {
  const used = o.used ?? [0.4, 0.5];
  const item = (metric: string, value: number, i?: string) => ({ metric, value, item: i, unit: '' });
  return {
    host: 'm1',
    brokers: used.map((u, i) => ({ id: i + 1, log_dirs: [dir(i + 1, `/data/broker-${i + 1}/logs`, u)] })),
    metrics: o.metrics === null ? null : {
      at: NOW, live: true, state: o.state,
      items: [...used.map((u, i) => item('fs_used_ratio', u, `/data/broker-${i + 1}`)), item('fs_used_ratio', 0.2, '/'), item('cpu_busy', o.cpuNow ?? 0.3), item('memory_used_ratio', 0.4)],
    } as never,
    hostGrid: grid({ 'm1|cpu_busy|': o.cpu ?? [0.3, 0.3, 0.3, 0.3], 'm1|net_receive_bytes|eth0': [1, 2, null, 4], 'm1|net_receive_bytes|eth1': [1, null, null, 1] }, o.cpuHot ? { 'm1|cpu_busy|': o.cpuHot } : {}),
    flows: grid({ '1|bytes_in': [1, 1, 1, 100], '2|bytes_in': [1, 1, 1, 300], '1|bytes_out': [1, 1, 1, 50], ...(o.out === null ? {} : { '2|bytes_out': [1, 1, 1, 50] }) }),
    estimated: [],
    ratio: null,
    isr: grid({ 1: [0, 2, 0, 0], 2: [0, 1, 0, 0], 9: [50, 50, 50, 50] }),
    disks: (o.disks ?? []) as never,
    at: o.at,
    now: NOW,
  };
}
const top = (o: O = {}, more: object = {}) => topline({ facts: facts(input(o)), lot: null, level: undefined, cause: null, words, ...more });
const said = (r: ReturnType<typeof top>) => [r.verdict.niveau, plain(r.verdict.nom), plain(r.verdict.texte)];
const sat = (i: number, more: object) => ({ scope: 'host', name: 'm1', item: `/data/broker-${i}`, status: 'full_in', ...more });

test('the disks: those of the brokers first, the system disk named by the screen', () => {
  const f = facts(input());
  assert.deepEqual(f.disks.map((d) => [d.name, d.brokers, d.used, d.level]), [['broker-1', [1], 0.4, 'ok'], ['broker-2', [2], 0.5, 'ok'], [null, [], 0.2, 'ok']]);
  assert.deepEqual(f.received, [2, 2, null, 5]);
  assert.deepEqual(f.nics, ['eth0', 'eth1']);
  assert.deepEqual(f.brokers.map((b) => b.id), [2, 1]);
  assert.deepEqual(f.isr, { max: 3, hours: 4 });
});

test('a silent agent and no agent: the brokers still say their disks, the rest is not known', () => {
  const mute = facts(input({ state: { tried: true, ok: false, since: NOW - 3600_000 } }));
  assert.deepEqual(mute.disks.map((d) => d.used === null ? null : Math.round(d.used * 10)), [4, 5, null]);
  assert.equal(mute.cpu.now, null);
  assert.deepEqual(said(top({ state: { tried: true, ok: false, since: NOW - 3600_000 } })), ['warn', 'Agent muet depuis 11:00', 'processeur, mémoire et réseau inconnus']);
  const none = top({ metrics: null });
  assert.equal(none.verdict.niveau, 'mute');
  assert.deepEqual(none.items.map((i) => i.id), ['disks', 'load', 'written', 'share', 'isr']);
  assert.deepEqual([none.items[1].valeur, (none.items[1] as { indisponible?: boolean }).indisponible], ['–', true]);
});

test('a disk over 85 % takes the verdict, with its soonest date within 60 days', () => {
  const r = top({ used: [0.88, 0.9], disks: [sat(1, { full_at: NOW + 30 * DAY, full_at_day: NOW + 2 * DAY, full_on: NOW + 2 * DAY, over_since: NOW - 3 * DAY }), sat(2, {})] });
  assert.deepEqual(said(r), ['warn', 'broker-1 : plein dès le 25/12', '88 % occupés, plus de 85 % depuis le 20/12']);
  assert.deepEqual(r.lu, { disk: '/data/broker-1' });
  assert.deepEqual([plain(r.items[0].valeur), plain(r.items[0].libelle)], ['2 disques sur 3', 'au-dessus de 85 %']);
  // Over from the first measure: « more than 7 days » only of a cluster that has as many.
  const from = (began?: number) => said(topline({ facts: facts({ ...input({ used: [0.88, 0.3], disks: [sat(1, { over_before: true })] }), began }), lot: null, level: undefined, cause: null, words }))[2];
  assert.equal(from(), '88 % occupés, plus de 85 % depuis plus de 7 jours');
  assert.equal(from(NOW - 30 * DAY), from());
  assert.equal(from(NOW - 3 * DAY), '88 % occupés, plus de 85 % depuis le 20/12 au moins');
  // Without a date, or at a past one, the fullest disk and its share.
  assert.deepEqual(said(top({ used: [0.86, 0.96], at: NOW, disks: [sat(1, { full_on: NOW + DAY })] })).slice(0, 2), ['bad', 'broker-2 : disque à 96 %']);
  // A disk at 85 % exactly of a host is not over.
  assert.equal(top({ used: [0.85, 0.3], disks: [sat(1, { full_on: NOW + DAY })] }).verdict.niveau, 'ok');
});

test('processor, then the return in the period, then the lot, then the level', () => {
  assert.deepEqual(said(top({ cpu: [0.3, 0.3, 0.8, 0.9], cpuNow: 0.9 })).slice(0, 2), ['bad', 'Processeur à 90 %']);
  assert.deepEqual(said(top({ cpu: [0.3, 0.92, 0.3, 0.3], cpuHot: { from: NOW / 1000 - 3 * 3600, to: NOW / 1000 - 2 * 3600, peak: 0.92 } })), ['ok', 'Va bien depuis 10:00', 'processeur à 92 % au plus']);
  const lot = { by: 'machine', groups: [{ name: 'm1', cells: { leaders: { uneven: true, times: 2.1 }, bytes_in: { uneven: true, times: 9 } } }] };
  assert.deepEqual(said(top({}, { lot })), ['warn', '9 fois plus d’écritures que les autres', 'Rien ne sature']);
  assert.deepEqual(said(top({}, { level: { state: 'bad' }, cause: '1 partition hors ligne' })).slice(0, 2), ['bad', '1 partition hors ligne']);
  assert.deepEqual(said(top()).slice(0, 2), ['ok', 'Rien ne sature']);
});

test('a broker without a value of now: no total, never a part', () => {
  const r = top({ out: null });
  assert.equal(plain(r.items[2].libelle), 'écrits, lu : pas mesuré');
  assert.equal(plain(r.items[3].valeur), 'broker 2 : 75 %');
});

test('the layers add up by broker, the mirror shares one scale and a disk that goes over its limit is dated', () => {
  const flow = (id: number, cells: (number | null)[]) => ({ id, in: cells, out: cells, nowIn: null, nowOut: null, estimated: false });
  assert.deepEqual(layers([flow(1, [1, null]), flow(2, [2, null])], 'in', 2), [[1, null], [3, null]]);
  assert.deepEqual(mirror(0, 100, [[3, null]], [[1]]), { base: 75, up: 3, down: 1, upH: 75, downH: 25 });
  const disk = (cells: (number | null)[]) => ({ level: 'warn', cells }) as never;
  const seen = passes({ disks: [disk([0.5, 0.9]), disk([0.9, 0.9])] }, 0.85, 0, 10);
  assert.deepEqual([seen.inside.map((p) => p.at), seen.before.length], [[10], 1]);
});

test('the values of a band share the unit said above them', () => {
  const one = inUnit([991 * 1024, 113 * 1024, null]);
  assert.match(one.unit, /^Ki/);
  assert.doesNotMatch(one.say(991 * 1024), /[A-Za-z]/);
});

test('the level served, the severe disk first, and a load that is not measured', () => {
  const hot = { cpu: [0.9, 0.3, 0.3, 0.3] };
  assert.equal(top(hot).verdict.niveau, 'ok');
  assert.deepEqual(said(top(hot, { level: { state: 'warn' } })).slice(0, 2), ['warn', 'Point ouvert']);
  assert.deepEqual(top({ used: [0.97, 0.86], disks: [sat(2, { full_on: NOW + 50 * DAY })] }).lu, { disk: '/data/broker-1' });
  const bare = input();
  bare.metrics!.items = bare.metrics!.items.filter((x) => x.metric !== 'cpu_busy');
  assert.equal(topline({ facts: facts(bare), lot: null, level: undefined, cause: null, words }).verdict.niveau, 'mute');
});

test('an agent whose reading failed is not a missing agent', () => {
  const f = facts({ ...input({ metrics: null }), unread: true });
  assert.deepEqual([f.none, f.unread, f.cpu.now], [false, true, null]);
  assert.deepEqual(said(topline({ facts: f, lot: null, level: undefined, cause: null, words })).slice(0, 2), ['mute', 'Mesures de l’agent pas lues']);
});

test('the mark of a hot stretch names what was hot', () => {
  assert.equal(hotKey('mem'), 'mhealth.band.hotMem');
  assert.equal(hotKey('cpu'), 'mhealth.band.hot');
});

test('a reading that could not be renewed is never green', () => {
  const ok = { niveau: 'ok' as const, nom: 'Rien à signaler', texte: 'x' };
  assert.deepEqual(blind(ok, 'Lecture de 12:00'), { niveau: 'mute', nom: 'Lecture de 12:00', texte: '' });
  assert.equal(blind(ok, undefined), ok);
  assert.equal(blind({ ...ok, niveau: 'bad' }, 'Lecture de 12:00').niveau, 'bad');
  const failed = (code: string) => readingFailed({ status: 'rejected', reason: { code } });
  assert.deepEqual([failed('internal'), failed('no_data'), failed('no_metrics')], [true, false, false]);
});

test('without an agent, two brokers on the same path are two disks', () => {
  const at = input({ metrics: null });
  at.brokers = [{ id: 1, log_dirs: [dir(1, '/var/kafka/data', 0.3)] }, { id: 2, log_dirs: [dir(2, '/var/kafka/data', 0.9)] }];
  const read = facts(at);
  assert.deepEqual(read.disks.map((d) => [d.item, d.path, d.name, d.brokers, Math.round(d.used! * 100)]), [
    ['/var/kafka/data#1', '/var/kafka/data', 'broker 1 · data', [1], 30],
    ['/var/kafka/data#2', '/var/kafka/data', 'broker 2 · data', [2], 90],
  ]);
});

test('a rate that leaves out messages of unknown size is told as a floor', () => {
  const i = input();
  const flows = { ...(i.flows as object), rows: (i.flows as { rows: object[] }).rows.map((r) => ((r as { key: string }).key === '1|bytes_in' ? { ...r, partial: [3], now_partial: true } : r)) } as never;
  const f = facts({ ...i, flows });
  const one = f.brokers.find((b) => b.id === 1)!;
  assert.deepEqual([one.partialIn, one.partialOut, one.nowInPartial, f.nowInPartial, f.nowOutPartial], [[3], [], true, true, false]);
  assert.match(plain(top({}, { facts: f }).items.find((x) => x.id === 'written')!.valeur), /^≥ /);
  // No part of a sum that is a floor.
  assert.equal(top({}, { facts: f }).items.find((x) => x.id === 'share')!.valeur, '–');
});

test('the replicas out of the ISR of a host: the hour of the most, and of the return', () => {
  const { isrPeak } = peakModule;
  assert.deepEqual(isrPeak([0, 2, 3, 0, null], 100, 60), { max: 3, at: 220_000, back: 280_000 });
  assert.deepEqual(isrPeak([0, 3, 3, 1], 100, 60), { max: 3, at: 160_000, back: null });
  assert.equal(isrPeak([0, 0, null], 100, 60), null);
  // The return written is that of the peak: a later, smaller episode does not move it.
  assert.deepEqual(isrPeak([0, 3, 1, 0, 2, 0], 100, 60), { max: 3, at: 160_000, back: 280_000 });
  const f = facts(input());
  assert.equal(f.isrPeak?.max, 3);
  assert.equal(f.isrPeak?.back, f.isrPeak!.at + 3600_000);
  assert.match(plain(top().items.find((i) => i.id === 'isr')!.bulle), /^au plus 3 à \d\d:\d\d, revenu à \d\d:\d\d$/);
});

test('a file system under the log directories of a broker takes the objective of the cluster', () => {
  const o = input();
  const metrics = { ...o.metrics!, items: [{ metric: 'fs_used_ratio', value: 0.78, item: '/', unit: '' }] } as never;
  const levels = (objective?: number) => facts({ ...o, metrics, objective }).disks.map((d) => d.level);
  assert.deepEqual(levels(0.7), ['warn']);
  assert.deepEqual(levels(), ['ok']);
});
