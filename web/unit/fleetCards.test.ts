// The cards of the fleet, their sizes and what they hold: `npm run test:unit`.
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { Issue } from '../src/lib/api/home';
import type { Words } from '../src/pages/fleet/says.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { arrange, columns, content, layout, shorten } = await import('../src/pages/fleet/cards.ts');
const { tight } = await import('../src/pages/fleet/says.ts');
const { en, fr } = await import('../src/lib/i18n/fleetBoard.ts');

const many = (n: number, red = 3, unread: number[] = [], envs = ['development', 'production', 'preproduction']) =>
  Array.from({ length: n }, (_, i) => ({ id: `c${i}`, environment: envs[i % envs.length], read: !unread.includes(i), red: i < red }));

test('one cluster is one big card, narrow or short of width a middle one', () => {
  assert.deepEqual(layout(1, 1130, 570), { size: 'l', per: 1, height: 380, tiles: false });
  assert.equal(layout(1, 1130, 300).height, 284);
  assert.deepEqual(layout(1, 450, 570), { size: 'm', per: 1, height: 230, tiles: false });
  // a narrow drawing is as high as what it holds: a height taken from it would shrink at each measure
  assert.equal(layout(1, 600, 300).height, layout(1, 600, 900).height);
});

test('the card is the biggest that holds the whole fleet, and below it the fleet is cards and tiles', () => {
  const at = (n: number) => layout(n, 1130, 570);
  assert.equal(at(4).size, 'l');
  assert.ok(['m', 'l'].includes(at(9).size));
  assert.equal(at(14).size, 's');
  assert.equal(at(14).tiles, false);
  assert.deepEqual([at(40).size, at(40).tiles], ['s', true]);
  assert.deepEqual(layout(9, 390, 700), { size: 's', per: 1, height: 136, tiles: true });
  assert.equal(layout(5, 390, 700).tiles, false);
});

test('fourteen clusters are fourteen cards in the windows of 1440 x 900 and 1536 x 864', () => {
  // the width and the height that the page leaves to the drawing there
  for (const [w, h] of [[1106, 574], [1203, 538]]) {
    const a = arrange(many(14), w, h);
    assert.deepEqual([a.cards.length, a.tiles.length], [14, 0]);
    assert.ok(a.needs + 8 <= h, `${a.needs} in ${h}`);
  }
});

test('the cards go to the clusters read, the tiles to the others by environment in their order', () => {
  const list = many(40, 5, [1, 2]);
  const a = arrange(list, 1130, 570);
  assert.equal(a.layout.tiles, true);
  assert.ok(a.cards.length >= a.layout.per && a.cards.length % a.layout.per === 0);
  assert.ok(a.cards.every((c) => c.read), 'no cluster unread among the cards');
  assert.deepEqual(a.cards.map((c) => c.id), list.filter((c) => c.read).slice(0, a.cards.length).map((c) => c.id));
  assert.deepEqual(a.tiles.map((g) => g.environment), ['production', 'preproduction', 'development']);
  assert.equal(a.tiles[0].clusters[0].id, 'c1');
  assert.equal(a.cards.length + a.tiles.reduce((n, g) => n + g.clusters.length, 0), 40);
  assert.ok(a.tiles.every((g, i) => g.cols >= 1 && g.cols <= g.clusters.length && a.tiles[i]));
});

test('the unread are first among the tiles of their environment, and a cluster with no environment is in none', () => {
  const list = [...many(30, 0, [], ['production']), { id: 'x', environment: '', read: false, red: false }];
  const a = arrange([list[30], ...list.slice(0, 30)], 1130, 570);
  const none = a.tiles.find((g) => g.environment === 'none')!;
  assert.deepEqual(none.clusters.map((c) => c.id), ['x']);
  assert.equal(a.tiles.at(-1)!.environment, 'none');
});

test('every environment has its place, in the order of their priority', () => {
  const src = readFileSync(new URL('../src/lib/api/home.ts', import.meta.url), 'utf8');
  const order = [...src.match(/CLUSTER_ENVIRONMENTS = \[(.*?)\]/)![1].matchAll(/'(\w+)'/g)].map((m) => m[1]);
  assert.equal(order.length, 6);
  const a = arrange(many(70, 0, [], ['', ...order].reverse()), 1130, 570);
  assert.deepEqual(a.tiles.map((g) => g.environment), [...order, 'none']);
});

test('a fleet that holds is only cards, and the height it takes is told', () => {
  const a = arrange(many(14), 1130, 570);
  assert.deepEqual([a.cards.length, a.tiles.length], [14, 0]);
  assert.ok(a.needs <= 570);
  const big = arrange(many(40), 1130, 400);
  assert.ok(big.needs > 0);
  // the tiles leave some height: the cards take it, and the drawing still does not scroll
  const tall = arrange(many(40), 1130, 600);
  assert.ok(tall.tiles.length > 0 && tall.layout.height > 124 && tall.layout.height <= 186);
  assert.ok(tall.needs <= 600);
  // a tile keeps the width of its words, whatever the window
  for (const width of [946, 1106, 1205, 1590]) assert.ok(arrange(many(40, 5, [], ['production', 'preproduction', 'development', 'none']), width, 530).unit >= 148, `${width}`);
});

test('the columns go to the environment that would be the tallest', () => {
  assert.deepEqual(columns([20, 4, 4], 9), [7, 1, 1]);
  assert.deepEqual(columns([1, 1, 1, 1, 1, 1, 1], 9), [1, 1, 1, 1, 1, 1, 1]);
  assert.deepEqual(columns([1, 3, 1], 12), [1, 3, 1]);
});

test('what every name starts with is cut at a separator', () => {
  assert.deepEqual(shorten(['kafka-prod-par1', 'kafka-prod-ams1']), ['par1', 'ams1']);
  assert.deepEqual(shorten(['kafka-dev', 'kafka']), ['kafka-dev', 'kafka']);
  assert.deepEqual(shorten(['alone']), ['alone']);
});

test('a narrow drawing keeps the lines of cards while they are all red, tiles two by two', () => {
  const red = arrange(many(12, 12), 390, 700);
  assert.equal(red.cards.length, 12);
  const some = arrange(many(12, 1), 390, 700);
  assert.equal(some.cards.length, some.layout.per * 1);
  assert.equal(some.stacked, true);
  assert.ok(some.tiles.every((g) => g.cols === 2));
});

test('what a card holds: the ring, the lines of points, the curve', () => {
  assert.deepEqual(content('s', 260, 136, 5), { ring: 48, lines: 1, columns: 1, shown: 1, curve: 20, middle: 48, low: false });
  // the least height still holds the three lines beside the ring, of 13 px
  assert.deepEqual(content('s', 260, 124, 5), { ring: 40, lines: 1, columns: 1, shown: 1, curve: 20, middle: 40, low: true });
  const m = content('m', 340, 230, 5);
  assert.deepEqual([m.lines, m.curve, m.ring <= 78], [3, 38, true]);
  const l = content('l', 1000, 380, 9);
  assert.deepEqual([l.columns, l.lines, l.shown], [2, 4, 8]);
  assert.equal(content('l', 800, 300, 9).curve, 46);
  assert.equal(content('l', 800, 300, 9).columns, 1);
  assert.equal(content('m', 340, 190, 0).lines, 1);
  assert.equal(content('s', 260, 136, 1).lines, 1);
});

const text = (key: string, vars: Record<string, string | number> = {}) => {
  const s = (fr as Record<string, string>)[key];
  assert.ok(s !== undefined, key);
  return s.replace(/\{(\w+)\}/g, (_, v) => String(vars[v]));
};
const w: Words = { t: text, tn: (key, n, vars) => text(`${key}.${n > 1 ? 'other' : 'one'}`, { n, ...vars }), title: (l) => `title ${l.kind}` };
const line = (kind: string, more: object = {}) => ({ kind, severity: 'warn', total: 1, ...more }) as unknown as Issue;

test('a small card says the subject and its count, the whole sentence for the others', () => {
  assert.equal(tight(line('rule_crossed', { subject: 'lag/high' }), w), 'Seuil : high');
  assert.equal(tight(line('growing_lag', { total: 1 }), w), '1 retard croissant');
  assert.equal(tight(line('growing_lag', { total: 3 }), w), '3 retards croissants');
  assert.equal(tight(line('group_stuck', { total: 2 }), w), '2 consumer groups bloqués');
  assert.equal(tight(line('disk_saturation', { total: 2 }), w), '2 brokers, disque bientôt plein');
  assert.equal(tight(line('host_disk_full', { total: 2 }), w), 'Disques machine presque pleins');
  assert.equal(tight(line('host_disk_saturation'), w), 'Disque machine bientôt plein');
  assert.equal(tight(line('network_threads_saturated', { total: 2 }), w), 'Threads réseau saturés');
  assert.equal(tight(line('log_dir_offline', { total: 1 }), w), '1 répertoire hors service');
  for (const [kind, said] of [['replay_paused', 'Rejeu en pause'], ['brokers_versions_mixed', 'Versions mélangées'], ['agent_silent', 'Agent de métriques muet'], ['host_agent_silent', 'node_exporter muet']]) assert.equal(tight(line(kind), w), said);
  assert.equal(tight(line('retention_risk', { total: 2, items: [{ name: 'g', overrun: 5 }, { name: 'h', overrun: 1 }] }), w), '2 consumer groups en perte');
  assert.equal(tight(line('retention_risk', { items: [{ name: 'g' }] }), w), '1 consumer group, perte proche');
  assert.equal(tight(line('group_late', { total: 2 }), w), '2 consumer groups en retard');
  assert.equal(tight(line('cert_expiring', { items: [{ name: 'c', not_after: 1000 }] }), w, 5000), 'Certificat expiré');
  assert.match(tight(line('cert_expiring', { total: 2, items: [{ name: 'c', not_after: 5_000_000 }] }), w, 1000), /^2 certificats, dans /);
  assert.equal(tight(line('group_coordinator_lost', { total: 2 }), w), 'Coordinateur absent');
  assert.equal(tight(line('cluster_changed'), w), 'Un autre cluster répond');
});

test('the sentences of a small card exist in both languages, one and other', () => {
  for (const cat of [fr, en] as Record<string, string>[]) {
    for (const key of ['growing_lag', 'stopped_with_lag', 'group_stuck', 'retention_risk', 'retention_risk.lost', 'disk_saturation', 'host_disk_full', 'host_disk_saturation', 'log_dir_offline', 'cert_expiring.soon']) {
      assert.ok(cat[`park.tight.${key}.one`] && cat[`park.tight.${key}.other`], key);
    }
    for (const key of ['rule_crossed', 'network_threads_saturated', 'replay_paused', 'brokers_versions_mixed', 'agent_silent', 'host_agent_silent', 'cert_expiring.ended', 'group_coordinator_lost', 'cluster_changed']) assert.ok(cat[`park.tight.${key}`], key);
  }
});
