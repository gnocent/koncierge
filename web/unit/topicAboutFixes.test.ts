import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import test from 'node:test';
import type { TopicDetail } from '../src/lib/api/topics';
import type { Words } from '../src/pages/topic/about/top.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { across, arrange, delayOf, seen } = await import('../src/pages/topic/about/lanes.ts');
const { filled, loads } = await import('../src/pages/topic/about/facts.ts');
const { fr } = await import('../src/lib/i18n/topicAbout.ts');
const { topline } = await import('../src/pages/topic/about/top.ts');

const t = (key: string, p: Record<string, unknown> = {}) => (key === 'desc.set.diff' ? '≠ défaut' : fr[key as keyof typeof fr]).replace(/\{(\w+)\}/g, (_, k) => String(p[k]));
const words = { t, tn: (key: string, n: number, p: object = {}) => t(`${key}.${n > 1 ? 'other' : 'one'}`, { n, ...p }) } as unknown as Words;
const detail = (summary: object, more: object = {}) => ({ summary: { partitions: 1, replication: 3, min_isr: 2, brokers: [1, 2, 3], ...summary }, partitions: [{ id: 0, replicas: [1, 2, 3], isr: [1, 2, 3], size: 10 }], ...more }) as unknown as TopicDetail;
const run = (o: Partial<Parameters<typeof topline>[0]> = {}) => topline({ detail: detail({}), producers: 1, readers: [{}], brokers: 6, config: { 'retention.ms': '-1', 'retention.bytes': '-1' }, narrow: false, words, ...o });
const of = (r: ReturnType<typeof run>, id: string) => r.items.find((i) => i.id === id)!;

const keep = (more: object = {}, o: object = {}) => of(run({ detail: detail({}, more), ...o }), 'retention');

test('what can fall follows the smallest ISR, the replicas being added left aside', () => {
  const copies = (summary: object, p: object) => of(run({ detail: detail(summary, { partitions: [{ id: 0, replicas: [1, 2, 3], isr: [1, 2, 3] }, p] }) }), 'copies');
  assert.equal(copies({}, { id: 1, replicas: [1, 2, 3], isr: [1, 2] }).libelle, 'aucun broker ne peut tomber');
  const moving = copies({ replication: 4 }, { id: 1, replicas: [1, 2, 3, 4], isr: [1, 2, 3, 4], adding: [4] });
  assert.deepEqual([moving.valeur, moving.libelle], ['3 copies, 2 exigées', '1 broker peut tomber']);
  assert.equal(copies({ min_isr: 0 }, { id: 1, replicas: [1], isr: [1] }).indisponible, true);
});

test('a configuration that was not read is not a topic kept without limit', () => {
  const retention = { set_ms: -1, set_bytes: -1, unknown: { no_config: 1 } };
  assert.equal(keep({ retention }, { config: null }).indisponible, true);
  assert.equal(keep({ retention }, { config: { 'retention.ms': '3600000', 'retention.bytes': '-1' } }).valeur!.startsWith('gardé 1'), true);
});

test('compact and delete says the time too, a size is by partition', () => {
  const k = (policy: string) => of(run({ detail: detail({ compacted: true }), config: { 'cleanup.policy': policy, 'retention.ms': '3600000' } }), 'retention').libelle;
  assert.equal(k('compact'), 'garde le dernier de chaque clé');
  assert.match(k('compact,delete'), /effacé après 1/);
  assert.match(keep({}, { config: { 'retention.ms': '-1', 'retention.bytes': '1073741824' } }).libelle, /au plus par partition$/);
});

test('up to date is only said of who is', () => {
  const d = (age: number | null, open = false, lag: number | null = 5) => delayOf({ lag, age, open, late: false }).kind;
  assert.deepEqual([d(10), d(90), d(10, true), d(90, true), d(null), d(null, false, null), d(null, false, 0)], ['upToDate', 'behind', 'unread', 'atLeast', 'unread', 'unknown', 'upToDate']);
  const [g] = seen([{ group: 'g', members: 1, rate: 0, rate_unknown: true, lag: 5, behind: { lo: 90_000, open: true, age: 90_000 } } as never], []);
  assert.deepEqual([g.rate, g.open, g.age], [null, true, 90]);
});

test('a rack of the readers that is not known says nothing', () => {
  assert.equal(across({ name: 'g', copies: { cross_rack: 0, unknown_rack: 3 } }), null);
  assert.equal(across({ name: 'g', copies: { cross_rack: 2 } }), 2);
});

test('a stopped reader keeps its line', () => {
  const p = arrange(12, 9, 36, 700, 9);
  assert.equal(p.boxes.length - (p.folded ? 1 : 0), 9);
});

test('a broker writes the sum of its measured partitions, marked when some are not', () => {
  const l = loads([{ id: 0, leader: 1, replicas: [1, 2], isr: [1], rate: 3 }, { id: 1, leader: 1, replicas: [1] }, { id: 2, leader: 2, replicas: [2] }], [1, 2]);
  assert.deepEqual([l.get(1)!.rate, l.get(1)!.approx, l.get(2)!.rate, l.get(2)!.late], [3, true, null, 1]);
  const past = filled(loads([{ id: 0, leader: 1, replicas: [1] }], [1]), [{ name: '1', rate: 7, even: true }]);
  assert.deepEqual([past.get(1)!.rate, past.get(1)!.approx], [7, true]);
});
