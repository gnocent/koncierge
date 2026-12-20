// Unit tests of the pure parts of the dashboard page (count, placement): `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { boardPath, countText, isStale, placeStyle, shouldOpen } from '../src/lib/dashboardPage.ts';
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

import { objectHref, sizeSteps, stepSize } from '../src/lib/dashboardPage.ts';
import type { DashboardBlock, DashboardForm } from '../src/lib/api/dashboard.ts';

const form: DashboardForm = { name: 'line', min: { w: 4, h: 2 }, default: { w: 6, h: 3 }, max: { w: 12, h: 4 } };

test('size steps: min, default, max; at the bounds there is no step', () => {
  assert.deepEqual(sizeSteps(form).map((s) => `${s.w}x${s.h}`), ['4x2', '6x3', '12x4']);
  assert.deepEqual(stepSize(form, 6, 3, -1), { w: 4, h: 2 });
  assert.deepEqual(stepSize(form, 6, 3, 1), { w: 12, h: 4 });
  assert.equal(stepSize(form, 4, 2, -1), undefined);
  assert.equal(stepSize(form, 12, 4, 1), undefined);
  assert.deepEqual(stepSize(form, 5, 2, 1), { w: 6, h: 3 });
  assert.deepEqual(sizeSteps({ ...form, min: form.default }).length, 2);
  assert.equal(stepSize(undefined, 1, 1, 1), undefined);
});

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
