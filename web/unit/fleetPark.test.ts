// What the column says of the whole fleet: `npm run test:unit`.
import assert from 'node:assert/strict';
import { readdirSync, readFileSync } from 'node:fs';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { FleetAction, FleetBlock, FleetItem } from '../src/lib/api/home';
import type { Words } from '../src/pages/fleet/says.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { countsOf, HEALTH_KINDS, linesOf, park, rank, subjectKey } = await import('../src/pages/fleet/park.ts');
const { fr, en } = await import('../src/lib/i18n/fleetBoard.ts');

const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), (fr as Record<string, string>)[key] ?? `?${key}`);
const w: Words = { t, tn: (key, n, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { n, ...vars }), title: (l) => `title:${l.kind}` };
const item = (id: string, more: object = {}) => ({ id, name: `kafka-${id}`, state: 'ok', level: { state: 'warn' }, counts: {}, totals: {}, summary: {}, ...more }) as unknown as FleetItem;
const line = (id: string, kind: string, severity: string, cls = 'problem', more: object = {}) => ({ id, kind, severity, class: cls, total: 2, ...more });
const block = (...lines: object[]) => ({ lines }) as unknown as FleetBlock;
const act = (cluster: string, id: string, kind: string, level: string, more: object = {}) => ({ id, cluster, kind, level, severity: level === 'upcoming' ? 'warn' : level, total: 2, ...more }) as unknown as FleetAction;

test('a subject is the key of its point: a rule apiece, two for the messages', () => {
  assert.equal(subjectKey(line('a', 'growing_lag', 'warn') as never), 'growing_lag');
  assert.equal(subjectKey(line('a', 'rule_crossed', 'warn', 'problem', { subject: 'lag-high' }) as never), 'rule_crossed:lag-high');
  assert.equal(subjectKey(line('a', 'retention_risk', 'warn', 'risk', { items: [{ name: 'x', overrun: 0 }] }) as never), 'retention_risk');
  assert.equal(subjectKey(line('a', 'retention_risk', 'warn', 'risk', { items: [{ name: 'x', overrun: 2 }] }) as never), 'retention_risk.lost');
});

test('the order to watch: critical, the state of the service, messages, the others; then the most clusters', () => {
  assert.equal(rank('growing_lag', true), 0);
  assert.equal(rank('disk_full', false), 1);
  assert.equal(rank('never', false), 1);
  assert.equal(rank('retention_risk.lost', false), 2);
  assert.equal(rank('retention_risk', false), 2);
  assert.equal(rank('rule_crossed:x', false), 3);
});

test('the three blocks of the column', () => {
  const items = [item('a'), item('b'), item('c', { state: 'unreachable' }), item('d', { state: 'never' }), item('e', { state: 'reading' }), item('f')];
  const blocks = {
    a: block(line('a1', 'broker_lost', 'severe', 'problem', { subject: '2' }), line('a2', 'disk_full', 'severe'), line('a3', 'growing_lag', 'warn'), line('a4', 'no_reader', 'info')),
    b: block(line('b1', 'growing_lag', 'warn'), line('b2', 'cert_expiring', 'warn', 'risk'), line('b3', 'broker_mute', 'warn')),
  };
  const actions = [act('b', 'b1', 'growing_lag', 'warn', { critical: true }), act('f', 'f1', 'group_late', 'warn'), act('f', 'f2', 'cert_expiring', 'upcoming')];
  const got = park(items, blocks, actions, w);
  // The block of a cluster that came wins, a cluster whose block did not come is read from the list of the server, in the order received.
  assert.deepEqual(got.now.map((n) => [n.c.id, n.more]), [['a', 1], ['c', 0]]);
  assert.equal(got.now[0].point.text, 'Broker 2 arrêté');
  assert.equal(got.now[1].point.text, 'Injoignable');
  assert.deepEqual(got.soon.map((s) => s.c.id), ['b', 'f']);
  assert.deepEqual(got.watch.map((g) => [g.key, g.on.map((o) => o.c.id), g.critical]), [
    ['growing_lag', ['a', 'b'], true],
    ['broker_mute', ['b'], false],
    ['never', ['d'], false],
    ['reading', ['e'], false],
    ['group_late', ['f'], false],
  ]);
});

test('the counts of a card are those of the column, its block come or not, and their sum is the attention of the server', () => {
  const a = item('a', { attention: 5 });
  const list = [act('a', 'a1', 'disk_full', 'severe'), act('a', 'a2', 'disk_saturation', 'upcoming', { severity: 'severe' }), act('a', 'a3', 'cert_expiring', 'upcoming'), act('a', 'a4', 'no_reader', 'info'), act('b', 'b1', 'disk_full', 'severe')];
  // the list of the server is cut: what it leaves out is to watch, never one colour for all
  assert.deepEqual(countsOf(a, undefined, list), { act: 2, watch: 2, ahead: 1 });
  assert.deepEqual(linesOf(a, undefined, list).map((l) => l.id), ['a1', 'a2', 'a3']);
  const come = block(line('a1', 'disk_full', 'severe'), line('a3', 'cert_expiring', 'warn', 'risk'), line('a4', 'no_reader', 'info'));
  assert.deepEqual(countsOf(a, come, list), { act: 1, watch: 0, ahead: 1 });
  assert.deepEqual(linesOf(a, come, list).map((l) => l.id), ['a1', 'a3']);
  // not read: its state is its one point, and it has no number
  assert.deepEqual(countsOf(item('c', { state: 'unreachable', attention: 1 }), undefined, list), { act: 0, watch: 0, ahead: 0 });
});

test('a fleet with nothing to do, and a cluster whose points are not read', () => {
  const quiet = park([item('a', { level: { state: 'ok' } })], { a: block() }, [], w);
  assert.deepEqual([quiet.now, quiet.soon, quiet.watch, quiet.unread], [[], [], [], []]);
  const mute = park([item('a', { level: { state: 'mute' } })], {}, [], w);
  assert.deepEqual(mute.unread.map((c) => c.id), ['a']);
});

test('every subject of the column has its name in both languages', () => {
  const keys = Object.keys(fr).filter((k) => k.startsWith('park.subject.'));
  assert.ok(keys.length >= 36);
  assert.deepEqual(Object.keys(en).filter((k) => k.startsWith('park.subject.')).sort(), keys.sort());
});

test('the kinds of the state of the service are those of the server', () => {
  const dirs = ['../../internal/diag', '../../internal/clusters'];
  const consts = new Map<string, string>();
  for (const d of dirs) {
    for (const f of readdirSync(new URL(`${d}/`, import.meta.url)).filter((n) => n.endsWith('.go') && !n.endsWith('_test.go'))) {
      for (const m of readFileSync(new URL(`${d}/${f}`, import.meta.url), 'utf8').matchAll(/^\s*(?:const\s+)?(\w+)\s*=\s*"(\w+)"/gm)) consts.set(m[1], m[2]);
    }
  }
  const src = readFileSync(new URL('../../internal/clusters/fleet_levels.go', import.meta.url), 'utf8');
  const list = /var healthKinds = \[\]string\{([^}]*)\}/.exec(src)![1];
  const names = [...list.matchAll(/(?:diag\.)?(\w+)/g)].map((m) => m[1]).filter((n) => !/^\s*$/.test(n));
  const values = names.map((n) => consts.get(n) ?? assert.fail(`unknown constant ${n}`));
  assert.deepEqual([...HEALTH_KINDS].sort(), [...values].sort());
});
