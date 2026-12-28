// The verdict and the five figures at the head of the screen of a share group: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { StoredEvent } from '../src/lib/api/alerts.ts';
import type { GroupDetail, LagGridAll } from '../src/lib/api/groups.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { groupModel } = await import('../src/lib/groupModel.ts');
const { topline } = await import('../src/pages/group/share/top.ts');
const { fr, en } = await import('../src/lib/i18n/groupShare.ts');

const catalogue = fr as Record<string, string>;
const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? `?${key}`);
const words = { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { ...vars, n }) } as never;

const AT = 2_000_000;
const COLS = 96;
interface O { produced?: number; verdict?: string; level?: string; lag?: number; behind?: number | null; open?: boolean; members?: number; ages?: number[]; read?: number | null; unreadable?: string; events?: StoredEvent[] }
function top(o: O = {}) {
  const members = Array.from({ length: o.members ?? 2 }, (_, i) => ({ id: `m${i}`, client_id: `app-${i}`, client_host: `10.0.0.${i}`, assigned: { jobs: [0, 1] } }));
  const lag = o.lag ?? 3000;
  const behind = o.behind === undefined ? 3_060_000 : o.behind;
  const positions = [0, 1].map((p) => ({ topic: 'jobs', partition: p, lag: p ? 0 : lag, produced: 5, behind: p || behind === null ? (p ? 0 : undefined) : behind, retention_left_open: !p && o.open }));
  const detail = {
    at: AT * 1000,
    summary: { name: 'g', type: 'share', protocol: 'simple', verdict: { name: o.verdict ?? 'slow' }, level: { state: o.level ?? 'warn' }, lag: o.unreadable ? undefined : lag, lag_bytes: o.unreadable ? undefined : 2048, lag_unreadable: o.unreadable },
    group: { name: 'g', state: 'Stable', members }, positions: o.unreadable ? [] : positions, positions_total: o.unreadable ? 0 : 2, brokers: [], roles: { coordinator: { id: 3 } },
  } as unknown as GroupDetail;
  const column = (v: number | null) => Array.from({ length: COLS }, () => v);
  const ages = column(null).map((_, i) => o.ages?.[i - (COLS - (o.ages?.length ?? 0))] ?? (o.ages ? 0 : 3060));
  const served = { live: true, from: AT - COLS * 900, step: 900, hours: COLS, total: { partitions: 2, late: 0, lag: column(lag), behind: ages, produced: column(o.produced ?? 10), read: column(o.read === undefined ? 7 : o.read), now: lag }, hosts: { rows: [] }, members: { rows: [] } } as unknown as LagGridAll;
  const model = groupModel({ detail, grids: {}, served, at: AT * 1000 });
  return topline({ model, group: detail, events: o.events ?? [], period: null, words });
}
const plain = (v: unknown) => String(v).replace(/\s/g, ' ');
const tiles = (r: ReturnType<typeof top>) => r.items.map((i) => [i.id, plain(i.valeur), plain(i.libelle)]);
const said = (r: ReturnType<typeof top>) => [r.verdict.niveau, r.verdict.nom.replace(/\d\d:\d\d/, 'H'), r.verdict.texte];

test('slow all along: what waits, its age, the pace, the members, the coordinator', () => {
  const r = top();
  assert.deepEqual(said(r), ['warn', 'Lent', '1 partition sur 2 en retard, stable en 24 h']);
  const [unread, age, ...others] = tiles(r);
  assert.match(unread.join(), /^unread,3 000,non acquittés, soit 2/);
  assert.match(age.join(), /^age,≈ 51.*,âge du plus ancien$/);
  assert.deepEqual(others, [
    ['acks', 'acquitte 70 %', '7 msg/s sur 10 produits'],
    ['members', '2 membres', 'sur 2 machines'],
    ['type', 'share, simple', 'coordonné par le broker 3'],
  ]);
});

test('slow since an hour seen in the period; an age without a known end', () => {
  assert.deepEqual(said(top({ ages: [0, 120, 300] })), ['warn', 'Lent depuis H', '1 partition sur 2 en retard']);
  assert.match(plain(top({ open: true }).items[1].valeur), /^plus de 51/);
});

test('stopped: since the last departure, without an hour when none is read', () => {
  const left = { id: 1, type: 'group_members_changed', ts_hi: (AT - 600) * 1000, details: { left: ['a', 'b', 'c', 'd'] } } as unknown as StoredEvent;
  const r = top({ verdict: 'stopped', level: 'bad', members: 0, events: [left], read: 0 });
  assert.deepEqual(said(r), ['bad', 'Arrêté depuis H', 'aucun membre, tout s’accumule']);
  assert.equal(r.items[3].valeur, 'aucun membre');
  assert.match(r.items[3].libelle, /^4 jusqu’à \d\d:\d\d$/);
  const unknown = top({ verdict: 'stopped', level: 'bad', members: 0 });
  assert.equal(unknown.verdict.nom, 'Arrêté');
  assert.equal(unknown.items[3].libelle, 'connecté');
});

test('healthy: all acknowledged at 0 only; idle', () => {
  assert.deepEqual(said(top({ verdict: 'healthy', level: 'ok', lag: 0, behind: 0, ages: [0] })), ['ok', 'Sain', 'tout est acquitté']);
  const waiting = top({ verdict: 'healthy', level: 'ok', lag: 12, behind: 4000, ages: [4] });
  assert.equal(waiting.verdict.texte, 'rien n’attend depuis une minute');
  assert.equal(top({ verdict: 'idle', level: 'ok', lag: 0, members: 0 }).verdict.texte, 'aucun membre, et rien n’attend');
});

test('a lag not read is a grey verdict with its cause and dashes, never 0', () => {
  const r = top({ unreadable: 'something broke', verdict: 'unknown', level: 'mute' });
  assert.deepEqual(said(r), ['mute', 'Retard inconnu', 'something broke']);
  for (const i of r.items.slice(0, 3)) assert.deepEqual([i.valeur, i.indisponible], ['–', true], i.id);
});

test('a partition that waits and is not dated: a dash, not up to date', () => {
  const r = top({ behind: null });
  assert.deepEqual([r.items[1].valeur, r.items[1].indisponible], ['–', true]);
});

test('the two catalogues hold the same keys', () => assert.deepEqual(Object.keys(en), Object.keys(fr)));

test('without a member nothing is acknowledged now; one produced message is singular', () => {
  assert.deepEqual(tiles(top({ verdict: 'stopped', members: 0, read: 10 }))[2], ['acks', 'acquitte 0 %', '0 msg/s sur 10 produits']);
  assert.equal(tiles(top({ produced: 1, read: 1 }))[2][2], '1 msg/s sur 1 produit');
});
