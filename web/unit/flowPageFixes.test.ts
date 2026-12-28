// The Flow screen never says more than it has measured: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { Flow, FlowNode } from '../src/lib/api/flow.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { topline } = await import('../src/pages/flow/top.ts');
const { adviceOf } = await import('../src/pages/flow/advice.ts');
const { detailOf } = await import('../src/pages/flow/detail.ts');
const { flowLines, REST_GROUPS } = await import('../src/pages/flow/model.ts');
const { flowRows, litRows } = await import('../src/pages/flow/table.ts');
const { chooseAxis, chooseView } = await import('../src/pages/flow/address.ts');
const { recounted } = await import('../src/pages/flow/issues.ts');
const { fr } = await import('../src/lib/i18n/flowPage.ts');

const catalogue = fr as Record<string, string>;
const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? `?${key}`);
const tn = (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { n, ...vars });
const words = { t, tn, bytes: (n: number) => `${n} o`, state: (s: string) => s } as never;
const KINDS: Record<string, string> = { t: 'topic', g: 'group', f: 'family', gf: 'group_family' };
const node = (id: string, more: Partial<FlowNode> = {}) => ({ id, kind: KINDS[id.split(':')[0]] ?? 'others', name: id.slice(id.indexOf(':') + 1), count: 1, rate: 10, pairs: 1, trouble: 0, readers: 1, ...more }) as FlowNode;
const read = (source: string, target: string, more: object = {}) => ({ kind: 'read', source, target, rate: 5, lag: 0, pairs: 1, trouble: 0, state: 'ok', ...more });
const flow = (more: object = {}) => ({ at: 0, level: 'topics', reads: { total: 1, late: 0, bad: 0 }, copies: {}, groups_total: 1, topics_total: 1, producers: [], topics: [node('t:a')], groups: [node('g:x')], links: [read('t:a', 'g:x')], ...more }) as unknown as Flow;
const head = (f: Flow, mute = false) => topline({ flow: f, mute, filtered: false, narrow: false, words });
const advice = (f: Flow, more: { axis?: 'topic' | 'broker'; zoom?: object; filtered?: boolean; mute?: boolean } = {}) => adviceOf({ flow: f, axis: 'topic', zoom: null, mute: false, words, ...more }).text;

test('late readings are never « Rien », whatever the kind of the nodes', () => {
  const late = { reads: { total: 3, late: 2, bad: 1 }, topics: [node('t:a', { trouble: 2, pairs: 3 })] };
  assert.match(advice(flow({ ...late, groups_by: 'family' })), /^Ouvrir le topic a : 2 lectures sur 3/);
  assert.match(advice(flow({ ...late, broker_load: [] }), { axis: 'broker' }), /^Ouvrir le topic a/);
  assert.match(advice(flow({ reads: late.reads, groups_by: 'family' })), /^2 lectures en retard/);
});

test('« Tout ce qui est produit est lu » asks for everything measured and clean', () => {
  assert.equal(head(flow()).verdict.nom, 'Tout ce qui est produit est lu');
  for (const more of [{ topics: [node('t:a', { no_reader: 1 })] }, { stopped_groups: 1 }, { reads: { total: 1, late: 0, bad: 0, unjudged: 2 } }, { no_reader_unknown: true }]) {
    assert.equal(head(flow(more)).verdict.nom, 'Aucune lecture en retard', JSON.stringify(more));
    assert.notEqual(advice(flow(more)), undefined);
  }
  const mute = head(flow(), true);
  assert.notEqual(mute.verdict.nom, 'Tout ce qui est produit est lu');
  assert.match(mute.verdict.texte, /à la dernière lecture/);
  assert.notEqual(advice(flow(), { mute: true }), 'Rien.');
  assert.notEqual(advice(flow({ stopped_groups: 1 })), 'Rien.');
  assert.match(advice(flow({ reads: { total: 0, late: 0, bad: 0, unjudged: 2 } })), /2 lectures pas jugées/);
});

test('a family read by a consumer group that is stopped is not painted sound', () => {
  const f = flow({ level: 'families', topics: [node('f:a', { pairs: 2, lag: 9 }), node('f:b')], groups: [node('g:x', { stopped: true }), node('g:y')], links: [read('f:a', 'g:x', { lag: 9 }), read('f:a', 'g:y'), read('f:b', 'g:y')] });
  const rows = flowRows(f, 'family', 'name', false);
  assert.equal(rows.find((r) => r.name === 'a')?.halted, 1);
  assert.equal(rows.find((r) => r.name === 'b')?.halted, undefined);
  // Stopped with nothing left to read: nothing to say.
  assert.equal(flowRows({ ...f, links: [read('f:a', 'g:x')] } as Flow, 'family', 'name', false).find((r) => r.name === 'a')?.halted, undefined);
});

test('a reading that is not judged is not « à jour »', () => {
  const f = flow({ links: [read('t:a', 'g:x', { pairs: 0 })], groups: [node('g:x', { pairs: 0 })] });
  const l = flowLines(f, null, { topics: 9, groups: 9 });
  assert.equal(l.groups[0].unjudged, true);
  assert.equal(l.links[0].pairs, 0);
  assert.equal(flowRows(f, 'topic', 'oldest', true)[0].unjudged, true);
});

test('a rate that is not measured is not written 0', () => {
  const late = { reads: { total: 1, late: 1, bad: 0 }, groups: [node('g:x', { rate: 0, trouble: 1, rate_partial: true } as never)], links: [read('t:a', 'g:x', { rate: 0, trouble: 1 })] };
  assert.equal(advice(flow({ ...late, topics: [node('t:a', { rate: 500 })] })), 'Ouvrir x : il est en retard, 500 msg/s sont produits.');
  assert.equal(advice(flow({ ...late, topics: [node('others:topics', { rate: 0 })], links: [read('others:topics', 'g:x', { rate: 0, trouble: 1 })] })), 'Ouvrir x : il est en retard.');
  assert.doesNotMatch(advice(flow(late), { zoom: { family: 'f' } }), /0 s/);
  const down = detailOf({ flow: flow({ broker_load: [{ id: 3, rack: 'r', rate: 0, read: 0, replication: 0, partitions: 0, coordinates: 0, replicas: 2, down: true }] }), lu: { kind: 'broker', name: '3' }, mute: false, past: false, operates: true, words })!;
  assert.ok(!JSON.stringify(down.rows).includes('msg/s'));
  assert.equal(down.said, 'ne répond pas');
});

test('only a consumer group has a way to its page; a fold and a family are told as such', () => {
  const f = flow({ groups: [node('gf:pay'), node('others:groups', { count: 12 })], links: [read('t:a', 'gf:pay'), read('t:a', 'others:groups')] });
  const d = detailOf({ flow: f, lu: { kind: 'topic', name: 'a' }, mute: false, past: false, operates: true, words })!;
  assert.ok(!d.ways.some((w) => w.path?.startsWith('/g/')));
  assert.equal(d.rows.find((r) => r.label === 'Lu par')!.value, 'famille pay, 12 autres consumer groups');
  assert.ok(d.ways.some((w) => w.query?.tab === 'consumers'));
});

test('the unevenness is only told where it is judged', () => {
  const f = flow({ broker_median: 10, broker_load: [] });
  assert.match(advice(f, { axis: 'broker' }), /Aucun broker/);
  assert.doesNotMatch(advice(f, { axis: 'broker', zoom: { family: 'f' } }), /Aucun broker/);
  assert.doesNotMatch(advice(f, { axis: 'broker', filtered: true }), /Aucun broker/);
});

test('the nature filter recounts the readings and no longer tells the consumer groups', () => {
  const r = recounted(flow({ reads: { total: 9, late: 5, bad: 2 }, links: [read('t:a', 'g:x', { trouble: 1 })] }));
  assert.deepEqual(r.reads, { total: 1, late: 1, bad: 0, unjudged: 0 });
  assert.equal(head(r).items.find((i) => i.id === 'read')!.libelle, 'lus');
});

test('the folded consumer groups count readings, and are not « à jour » with stopped ones', () => {
  const groups = [node('g:a', { trouble: 6, pairs: 6, state: 'warn' }), node('g:b'), node('g:c', { stopped: true })];
  const rest = flowLines(flow({ groups, links: [] }), null, { topics: 9, groups: 1 }).groups.find((g) => g.id === REST_GROUPS)!;
  assert.equal(rest.late, 6);
});

test('a choice that the new axis or view cannot hold leaves the address', () => {
  const lu = { kind: 'family', name: 'f' } as const;
  assert.equal(chooseAxis('topic', lu).lu, null);
  assert.equal('lu' in chooseAxis('broker', lu), false);
  assert.equal(chooseView(true, { kind: 'group', name: 'g' }, 'family').lu, null);
  assert.equal('lu' in chooseView(true, { kind: 'group', name: 'g' }, 'topic'), false);
  // The table of the end to end has a line by family beyond fourteen topics: the family chosen on the drawing stays chosen.
  assert.equal('lu' in chooseView(true, { kind: 'family', name: 'f' }, 'path'), false);
});

test('every line of the chosen consumer group is lit', () => {
  const f = flow({ topics: [node('t:a'), node('t:b')], links: [read('t:a', 'g:x'), read('t:b', 'g:x')] });
  assert.equal(litRows(flowRows(f, 'topic', 'name', false), { kind: 'group', name: 'x' }).length, 2);
});

test('what is read and up to date is violet, as « read » everywhere: green judges an age only', async () => {
  const { readFile } = await import('node:fs/promises');
  const read = (path: string) => readFile(new URL(`../src/${path}`, import.meta.url), 'utf8');
  assert.doesNotMatch(await read('pages/flow/Defs.svelte'), /var\(--ok\)/);
  const two = (await read('components/FlowChart.svelte')).match(/^\s*\.two [^{]*\{[^}]*\}/gm) ?? [];
  assert.ok(two.length);
  assert.deepEqual(two.filter((rule) => rule.includes('var(--ok)')), []);
});
