// The notes by subject and by keyword, few and many: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { BoardNote } from '../src/lib/api/flow.ts';
import { crowded, lines, onShelf, shelfCode, shelves, tiles } from '../src/pages/notes/shelves.ts';

const note = (id: number, more: Partial<BoardNote> = {}) => ({ id, title: `n${id}`, keywords: [], updated: id, ...more }) as BoardNote;
const stale = { kind: 'moved', object: 'topic', name: 'x' } as const;

test('by subject and by keyword, the largest first', () => {
  const notes = [note(1, { team: 'A' }), note(2, { cluster: 'c', keywords: ['k'] }), note(3, { cluster: 'c', stale }), note(4, { keywords: ['k', 'j'] })];
  assert.deepEqual(shelves(notes, 'subject').map((s) => [s.kind, s.name, s.notes.map((n) => n.id)]), [['cluster', 'c', [3, 2]], ['general', '', [4]], ['team', 'A', [1]]]);
  assert.deepEqual(shelves(notes, 'keyword').map((s) => [s.kind, s.name, s.notes.length]), [['none', '', 2], ['keyword', 'k', 2], ['keyword', 'j', 1]]);
});

test('lines up to 14 notes, tiles beyond', () => {
  const of = (n: number) => shelves(Array.from({ length: n }, (_, i) => note(i, { team: `t${i % 3}` })), 'subject');
  assert.equal(crowded(of(14)), false);
  assert.equal(crowded(of(15)), true);
  const l = lines(of(14), { width: 664, height: 568, narrow: false });
  assert.deepEqual([l.groups.length, l.notes.length, l.ribbons.length], [3, 14, 14]);
  for (const b of [...l.groups, ...l.notes]) assert.ok(b.h > 0 && b.y >= 38 && b.y + b.h <= 522 && b.x + b.w <= 14 + 664);
});

test('300 notes in tiles: none lost, none outside', () => {
  const groups = shelves(Array.from({ length: 300 }, (_, i) => note(i, { keywords: [`k${i % 40}`, 'all'] })), 'keyword');
  const l = tiles(groups, { width: 664, height: 568 });
  assert.equal(l.tiles.length, 41);
  for (const q of l.tiles) {
    assert.equal(q.sheets.length + q.hidden, q.shelf.notes.length);
    for (const s of q.sheets) assert.ok(s.x + l.side <= q.x + q.w && s.y + l.side * 1.25 <= q.y + q.h, q.shelf.name);
  }
});

test('nothing', () => {
  assert.deepEqual(shelves([], 'subject'), []);
  assert.deepEqual(lines([], { width: 664, height: 568, narrow: true }).notes, []);
});

test('one shelf of the address', () => {
  const notes = [note(1, { team: 'A', keywords: ['k'] }), note(2, { cluster: 'c' }), note(3)];
  assert.deepEqual(shelves(notes, 'subject').map(shelfCode), ['general', 'team:A', 'cluster:c']);
  assert.deepEqual(onShelf(notes, 'subject', 'team:A').map((n) => n.id), [1]);
  assert.deepEqual(onShelf(notes, 'keyword', '-').map((n) => n.id), [2, 3]);
  assert.equal(onShelf(notes, 'keyword', '').length, 3);
  assert.equal(onShelf(notes, 'subject', 'team:Z').length, 0);
});
