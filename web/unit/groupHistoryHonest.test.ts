// What the History tab of a consumer group says of what it has not read, and the hours of its axes across a change of clock: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';

process.env.TZ = 'Europe/Paris';
const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'local' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { journal } = await import('../src/pages/group/history/table.ts');
const { topline } = await import('../src/pages/group/history/top.ts');
const { momentTicks, nextDeparture } = await import('../src/pages/group/history/detail.ts');
const { commitSaid } = await import('../src/pages/group/history/marks.ts');
const { timeAxis } = await import('../src/lib/groupDraw.ts');
const { clock, ticks } = await import('../src/components/lanes/clock.ts');
const { fr } = await import('../src/lib/i18n/groupHistoryTab.ts');

const catalogue = fr as Record<string, string>;
const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? `?${key}`);
const words = { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { ...vars, n }) } as never;

const DAY = 86_400;
const NOW = 20 * DAY + 12 * 3600;
const facts = (o: object = {}) => ({ story: { atLeast: false, since: NOW - DAY, mover: null, moves: [], departures: 0, arrivals: 0, stoppedMs: 0 }, since: NOW - DAY, rung: [], near: [], done: [], unread: false, commits: { now: 144, last: NOW - 2, steady: true, why: null }, moment: null, caught: null, changes: null, assignMs: null, often: false, restless: false, ...o }) as never;
const model = { now: NOW, win: { from: NOW - DAY, step: 900, cols: 96 }, since: NOW - DAY, cut: false, spell: null, members: [], total: { late: 0, partitions: 6, rows: [], behindCells: [], lagCells: [] } } as never;
const group = { group: { members: [{}, {}] }, summary: {} } as never;

test('a chronicle never read: the table says so, and never that no alert rang', () => {
  const r = journal({ model, facts: facts({ unread: true }), moves: [], group, words });
  const unread = r.lines.find((l) => l.key === 'unread')!;
  assert.match(`${unread.what} ${unread.rest}`, /non lu/i);
  assert.doesNotMatch(r.lines.find((l) => l.key === 'calm')!.rest, /alerte|geste/i);
});

test('a chronicle never read: neither « 0 alert » nor « nothing disturbed it »', () => {
  const r = topline({ model, facts: facts({ unread: true }), group, narrow: false, words });
  assert.equal(r.verdict.niveau, 'mute');
  const tile = r.items.find((i) => i.id === 'alerts')!;
  assert.doesNotMatch(JSON.stringify(tile), /aucune règle|0 alerte/);
});

const around = (others: [number | null, number | null]) => ({
  group: { produced: [null, null], read: [null, null] },
  slowed: { who: 'machine', host: 'a' },
  machines: [{ host: 'a', read: [100, 20], produced: [100, 100] }, { host: 'b', read: others, produced: [100, 100] }],
  members: [{ id: 'm', name: 'm', host: 'a', read: [100, 20], produced: [100, 100] }],
}) as never;

test('« the others hold » is calculated, on the ticks and in the table', () => {
  const tick = (o: [number | null, number | null]) => momentTicks({ kind: 'began', around: around(o), near: 0, commits: [1, 1], steady: true }).find((k) => k.kind === 'others')!.good;
  assert.deepEqual([tick([100, 100]), tick([100, 70]), tick([100, null])], [true, false, null]);
  const said = (o: [number | null, number | null]) => journal({ model, facts: facts({ moment: { at: NOW - 3600, kind: 'began', around: around(o), change: null, still: true } }), moves: [], group, words }).lines.find((l) => l.key === 'slow')!.rest;
  assert.match(said([100, 100]), /tient/);
  assert.doesNotMatch(said([100, 70]), /tient/);
});

test('what is not measured has neither a tick nor a cross', () => {
  const t = momentTicks({ kind: 'began', around: null, near: 0, commits: [100, null], steady: false });
  assert.equal(t.find((k) => k.kind === 'commits')!.good, null);
  const gone = momentTicks({ kind: 'gone', left: 2, around: null, near: 0, commits: [null, null], steady: false });
  assert.deepEqual(gone.filter((k) => k.kind !== 'members').map((k) => k.good), [null, null, null]);
});

test('without a known departure, the last commit dates it; « nothing » only when every slice was read at zero', () => {
  const slice = (from: number, v: number) => ({ from, to: from + 300, v });
  const zero = { slices: [slice(0, 0), slice(300, 0)], last: null, lateSince: null };
  assert.deepEqual(commitSaid(zero, null), { kind: 'zero' });
  assert.deepEqual(commitSaid({ ...zero, slices: [slice(0, 5)], last: 200 }, null), { kind: 'since', at: 200 });
  assert.deepEqual(commitSaid({ ...zero, last: 200 }, 100), { kind: 'since', at: 100 });
  assert.equal(commitSaid({ ...zero, lateSince: 600 }, null).kind, 'unknown');
  assert.equal(commitSaid({ ...zero, slices: [slice(0, 0), slice(3000, 0)] }, null).kind, 'unknown');
  assert.equal(commitSaid({ ...zero, slices: [slice(0, 5)] }, null).kind, 'unknown');
});

test('a next departure already past is not written', () => {
  assert.equal(nextDeparture(1000, 600, 1200), 1600);
  assert.equal(nextDeparture(1000, 600, 12_000), null);
});

const local = (ms: number) => -new Date(ms).getTimezoneOffset();
const hhmm = (ms: number) => new Date(ms).toLocaleTimeString('fr-FR', { hour: '2-digit', minute: '2-digit' });
const ddmm = (ms: number) => new Date(ms).toLocaleDateString('fr-FR', { day: '2-digit', month: '2-digit' });
for (const [change, day] of [['autumn', Date.UTC(2026, 9, 25, 1)], ['spring', Date.UTC(2027, 2, 28, 1)]] as const) {
  test(`${change}: each mark of an axis takes the offset of its own date`, () => {
    for (const [span, short] of [[DAY, false], [7 * DAY, false], [6 * 3600, true]] as const) {
      const now = day / 1000 + span / 2;
      const a = timeAxis({ from: now - span, now, short, x0: 0, x1: 2000, offsetMin: (s: number) => local(s * 1000) });
      assert.ok(a.hours.length > 2);
      for (const h of a.hours) assert.equal(h.label, span > 26 * 3600 ? ddmm(h.t * 1000) : hhmm(h.t * 1000));
      if (span > 26 * 3600) {
        assert.equal(new Set(a.hours.map((h) => h.label)).size, a.hours.length);
        for (const h of a.hours) assert.equal(hhmm(h.t * 1000), '00:00');
      }
    }
  });
  test(`${change}: the lanes write their marks at round local hours`, () => {
    for (const span of [DAY, 7 * DAY]) {
      const to = day + (span * 1000) / 2;
      const c = clock({ from: to - span * 1000, to, now: to, x0: 0, x1: 2000, full: 530 });
      const list = ticks(c, local);
      assert.ok(list.length > 2);
      for (const k of list) {
        if (k.day) assert.equal(hhmm(k.at), '00:00');
        else assert.equal(new Date(k.at).getMinutes() % 15, 0, hhmm(k.at));
        if (!k.day && span === 7 * DAY) assert.fail('a week is marked in days');
      }
      assert.equal(new Set(list.map((k) => (k.day ? ddmm(k.at) : `${ddmm(k.at)} ${hhmm(k.at)}`))).size, list.length);
    }
  });
}
