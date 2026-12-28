// The clicks of the exchanges: what a choice narrows to, and the ribbons it keeps.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { exchangeUndo, exchangeZoom, onlyOf, pickedOf, touches } from '../src/pages/place/map/exchanges.ts';

const q = (s: string) => new URLSearchParams(s);

test('a family, a topic or a consumer group narrows the view, one at a time; the rest cannot', () => {
  assert.equal(exchangeZoom(q('by=exchanges&lu=family:orders'), 'family:orders'), 'by=exchanges&lu=family%3Aorders&family=orders');
  assert.equal(exchangeZoom(q('by=exchanges&family=orders'), 'topic:orders-v1'), 'by=exchanges&lu=topic%3Aorders-v1&topic=orders-v1');
  assert.equal(exchangeZoom(q('by=exchanges&topic=a'), 'group:g'), 'by=exchanges&lu=group%3Ag&group=g');
  assert.equal(exchangeZoom(q('family=orders'), 'family:orders'), null, 'already narrowed');
  assert.equal(exchangeZoom(q(''), 'rack:r1'), null);
  assert.equal(exchangeZoom(q(''), 'broker:1'), null);
});

test('the narrowing is read from the address, and taken off with the choice', () => {
  assert.deepEqual(onlyOf(q('group=g')), { group: 'g' });
  assert.deepEqual(onlyOf(q('by=exchanges')), {});
  assert.equal(exchangeUndo(q('by=exchanges&lu=group%3Ag&group=g')), 'by=exchanges');
  assert.equal(exchangeUndo(q('by=exchanges')), null);
  assert.deepEqual(pickedOf('family:a:b'), ['family', 'a:b']);
  assert.equal(pickedOf('rack:r1'), null);
  assert.equal(pickedOf('family:'), null);
});

test('a choice keeps the ribbons that touch it and says nothing when it is not drawn', () => {
  const lines = { families: ['n:orders'], groups: ['n:billing'] };
  const rack = (kind: string, name: string) => (kind === 'broker' && name === '1' ? 'r1' : undefined);
  const produced = { kind: 'produced' as const, from: 'n:orders', to: 'r1' };
  const read = { kind: 'read' as const, from: 'r2', to: 'n:billing' };
  const copy = { kind: 'copy' as const, from: 'r1', to: 'r2' };
  assert.equal(touches(produced, 'family:orders', rack, lines), true);
  assert.equal(touches(read, 'family:orders', rack, lines), false);
  assert.equal(touches(read, 'group:billing', rack, lines), true);
  assert.equal(touches(copy, 'rack:r2', rack, lines), true);
  assert.equal(touches(produced, 'rack:r2', rack, lines), false);
  assert.equal(touches(produced, 'broker:1', rack, lines), true);
  assert.equal(touches(read, 'broker:1', rack, lines), false);
  assert.equal(touches(produced, 'family:other', rack, lines), null);
  assert.equal(touches(produced, 'broker:9', rack, lines), null);
  assert.equal(touches(produced, null, rack, lines), null);
});
