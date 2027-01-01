// Unit tests of the pure parts of the dashboard page (count, placement): `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { boardPath, countText, isStale, placeStyle, shouldOpen, wallCell } from '../src/lib/dashboardPage.ts';
import { en, fr } from '../src/lib/i18n/dashboard.ts';
import type { Tr } from '../src/lib/dashboardDescribe.ts';
import type { DashboardView } from '../src/lib/api/dashboard.ts';

const mk = (cat: Record<string, string>): Tr => ({
  t: (k, v = {}) => (cat[k] ?? k).replace(/\{(\w+)\}/g, (_, n) => String(v[n])),
});

test('count text, plural and singular, fr and en', () => {
  assert.equal(countText(5, 3, mk(fr)), '5 blocs sur 12 · 3 lignes');
  assert.equal(countText(1, 1, mk(fr)), '1 bloc sur 12 · 1 ligne');
  assert.equal(countText(1, 2, mk(fr)), '1 bloc sur 12 · 2 lignes');
  assert.equal(countText(5, 3, mk(en)), '5 blocks of 12 · 3 rows');
});

test('placement reads layout, 0-based to CSS lines', () => {
  const view = {
    blocks: [{ id: 'a', w: 4, h: 2 }, { id: 'b', w: 2, h: 1 }],
    layout: [{ col: 0, row: 0 }, { col: 4, row: 1 }],
  } as unknown as DashboardView;
  assert.equal(placeStyle(view, 0), 'grid-column:1 / span 4;grid-row:1 / span 2');
  assert.equal(placeStyle(view, 1), 'grid-column:5 / span 2;grid-row:2 / span 1');
  assert.equal(placeStyle(view, 2), '');
});

import { isPairs, objectHref, objectLabel, objectPath } from '../src/lib/dashboardPage.ts';
import type { DashboardBlock } from '../src/lib/api/dashboard.ts';

test('object link: one named object has its page, otherwise the cluster', () => {
  const b = (object: string, names: string[]) => ({ object, selection: { mode: 'names', names } }) as unknown as DashboardBlock;
  assert.equal(objectHref(b('topic', ['orders.paid']), 'prod-paris'), '/c/prod-paris/t/orders.paid');
  assert.equal(objectHref(b('group', ['a', 'b']), 'prod-paris'), '/c/prod-paris');
  assert.equal(objectHref(b('cluster', ['x']), 'p'), '/c/p');
});

test('object link of a cluster state block: the cluster when it has one, the fleet home otherwise', () => {
  const b = (clusters: string[]) => ({ form: 'cluster_state', clusters, selection: { mode: 'names', names: [] } }) as unknown as DashboardBlock;
  assert.equal(objectHref(b(['prod-paris']), ''), '/c/prod-paris');
  assert.equal(objectHref(b(['a', 'b']), ''), '/');
});

test('board path and when the assistant opens it', () => {
  assert.equal(boardPath(''), '/dashboard');
  assert.equal(boardPath('prod'), '/c/prod/dashboard');
  assert.equal(shouldOpen('/dashboard', ''), false);
  assert.equal(shouldOpen('/dashboard/', ''), false);
  assert.equal(shouldOpen('/c/prod/dashboard/', 'prod'), false);
  assert.equal(shouldOpen('/c/prod/dashboard', ''), true);
  assert.equal(shouldOpen('/c/prod/topics', 'prod'), true);
});

test('isStale ignores only an answer older than the last asked', () => {
  assert.equal(isStale(1, 2), true);
  assert.equal(isStale(2, 2), false);
});

test('wallCell: the largest square cell that fits the wall, rows and gaps included', () => {
  assert.equal(wallCell(1920, 1080, 6, 8), 152); // the width limits: (1920 - 88) / 12
  assert.equal(wallCell(1920, 1080, 13, 8), 75); // the height limits: (1080 - 96) / 13
  assert.equal(wallCell(1920, 1080, 16, 8), 60);
  assert.equal(wallCell(1920, 1080, 0, 8), 152); // no row: fills the width
  assert.equal(wallCell(100, 50, 40, 8), 0); // never negative
});

test('object link of the forms thread, events and saturation', () => {
  const b = (form: string, object: string, mode: string, names: string[]) => ({ form, object, selection: { mode, names } }) as unknown as DashboardBlock;
  assert.equal(objectHref(b('thread', 'topic', 'names', ['orders.paid']), 'p'), '/c/p/t/orders.paid');
  assert.equal(objectHref(b('thread', 'group', 'names', ['billing']), 'p'), '/c/p/g/billing');
  assert.equal(objectHref(b('events', 'cluster', 'all', []), 'p'), '/c/p/events');
  assert.equal(objectHref(b('saturation', 'broker', 'names', ['3']), 'p'), '/c/p/b/3');
  assert.equal(objectHref(b('saturation', 'rack', 'names', ['r1']), 'p'), '/c/p/rack/r1');
  assert.equal(objectHref(b('saturation', 'host', 'names', ['m 1']), 'p'), '/c/p/m/m%201');
  assert.equal(objectHref(b('saturation', 'host', 'all', []), 'p'), '/c/p');
  assert.equal(objectPath('p', 'host', 'vm-a'), '/c/p/m/vm-a');
});

test('a pair group|topic: labelled topic · group, opens its group', () => {
  assert.equal(objectLabel('billing|orders.v2', true), 'orders.v2 · billing');
  assert.equal(objectLabel('orders.v2', true), 'orders.v2');
  assert.equal(objectLabel('a|b|orders', true), 'orders · a|b'); // the cut is at the last "|"
  assert.equal(objectPath('k', 'group', 'billing|orders.v2', true), '/c/k/g/billing');
  assert.equal(objectPath('k', 'group', 'billing'), '/c/k/g/billing');
  assert.equal(objectPath('k', 'topic', 'orders.v2'), '/c/k/t/orders.v2');
});

test('a consumer group whose name holds a bar is left whole unless the block shows pairs', () => {
  assert.equal(objectLabel('a|b'), 'a|b');
  assert.equal(objectPath('k', 'group', 'a|b'), '/c/k/g/a%7Cb');
  const delay = { object: 'group' as const, measure: 'group_topic_delay', form: 'heat' };
  assert.equal(isPairs(delay), true);
  assert.equal(isPairs({ ...delay, form: 'saturation' }), false); // not a form that unfolds the pairs
  assert.equal(isPairs({ ...delay, measure: 'group_lag' }), false);
  assert.equal(isPairs({ ...delay, object: 'topic' }), false);
});
