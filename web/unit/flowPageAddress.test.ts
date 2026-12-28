import assert from 'node:assert/strict';
import { test } from 'node:test';
import { chooseAxis, chooseLu, chooseView, fineParams, opening, readAddress, removeZoom } from '../src/pages/flow/address.ts';

const q = (s: string) => new URLSearchParams(s);
/** The address after a patch, as router.set would leave it. */
const after = (s: string, patch: Record<string, string | null>) => {
  const out = q(s);
  for (const [k, v] of Object.entries(patch)) {
    if (v === null) out.delete(k);
    else out.set(k, v);
  }
  return decodeURIComponent(out.toString());
};

test('the axis: view wins over level, a zoom lights Topic', () => {
  assert.equal(readAddress(q('')).axis, 'family');
  assert.equal(readAddress(q('level=topics')).axis, 'topic');
  assert.equal(readAddress(q('view=physical')).axis, 'broker');
  assert.equal(readAddress(q('level=topics&view=physical')).axis, 'broker');
  for (const zoom of ['family=a', 'topic=a', 'group=a', 'group_family=a']) {
    assert.equal(readAddress(q(zoom)).axis, 'topic', zoom);
    assert.equal(readAddress(q(`${zoom}&view=physical`)).axis, 'broker', zoom);
  }
});

test('the view: Table with as=table, Drawing without', () => {
  assert.equal(readAddress(q('')).table, false);
  assert.equal(readAddress(q('as=table')).table, true);
});

test('one zoom, the most precise one', () => {
  const zoom = (s: string) => readAddress(q(s)).zoom;
  const all = 'family=f&group_family=gf&topic=t&group=g';
  assert.deepEqual(zoom(all), { topic: 't', group: 'g' });
  assert.deepEqual(zoom('family=f&group_family=gf&group=g'), { group: 'g' });
  assert.deepEqual(zoom('family=f&group_family=gf&topic=t'), { topic: 't' });
  assert.deepEqual(zoom('family=f&group_family=gf'), { group_family: 'gf' });
  assert.deepEqual(zoom('family=f'), { family: 'f' });
  assert.equal(zoom(''), null);
});

test('a consumer keeps its consumer group in the zoom', () => {
  assert.deepEqual(readAddress(q('member=g/c&group=g')).zoom, { group: 'g', member: 'g/c' });
  assert.deepEqual(readAddress(q('member=g/c')).zoom, { member: 'g/c' });
});

test('removing the zoom takes off the last name posed and leaves the others', () => {
  let s = 'family=f&group_family=gf&topic=t&group=g&q=x';
  for (const left of ['family=f&group_family=gf&topic=t&q=x', 'family=f&group_family=gf&q=x', 'family=f&q=x', 'q=x']) {
    s = after(s, removeZoom(q(s)));
    assert.equal(s, left);
  }
  assert.equal(after('family=f&topic=t', removeZoom(q('family=f&topic=t'))), 'family=f');
  assert.deepEqual(removeZoom(q('q=x')), {});
  // The machine that the link named goes with its brokers.
  assert.equal(after('view=physical&broker=1,2&on=host:m', removeZoom(q('view=physical&broker=1,2&on=host:m'))), 'view=physical');
  assert.equal(after('view=physical&broker=1,2&on=host:m', chooseAxis('topic')), 'level=topics');
  // A family posed after a broker goes first.
  assert.equal(after('view=physical&broker=3&family=f', removeZoom(q('view=physical&broker=3&family=f'))), 'view=physical&broker=3');
});

test('the level posed with a topic goes with it, and the topic chosen with it', () => {
  assert.equal(after('lu=topic:t&topic=t&level=topics', removeZoom(q('lu=topic:t&topic=t&level=topics'))), '');
  assert.equal(after('level=topics&lu=topic:t&topic=t', removeZoom(q('level=topics&lu=topic:t&topic=t'))), 'level=topics&lu=topic:t');
});

test('choosing an axis: Family removes every zoom, the two others keep it', () => {
  const s = 'view=physical&family=f&topic=t&group=g&group_family=gf&trouble=1';
  assert.equal(after(s, chooseAxis('family')), 'trouble=1');
  assert.equal(after(s, chooseAxis('topic')), 'family=f&topic=t&group=g&group_family=gf&trouble=1&level=topics');
  assert.equal(after('level=topics&family=f', chooseAxis('broker')), 'family=f&view=physical');
  assert.equal(after('as=table', chooseView(false)), '');
  assert.equal(after('', chooseView(true)), 'as=table');
});

test('the chosen object: read, chosen, taken off by a second click', () => {
  for (const kind of ['family', 'topic', 'group', 'group_family', 'broker']) {
    assert.deepEqual(readAddress(q(`lu=${kind}:a:b`)).lu, { kind, name: 'a:b' });
  }
  for (const s of ['', 'lu=', 'lu=topic', 'lu=topic:', 'lu=rack:a']) assert.equal(readAddress(q(s)).lu, null, s);
  const lu = { kind: 'group', name: 'g' } as const;
  assert.equal(after('', chooseLu(lu)), 'lu=group:g');
  assert.equal(after('lu=group:g', chooseLu(lu)), 'lu=group:g');
  assert.equal(after('lu=topic:t', chooseLu(lu)), 'lu=group:g');
  assert.equal(after('lu=group:g', chooseLu(null)), '');
});

test('at opening members and lag are taken off, members=1 on a group chooses it', () => {
  assert.equal(after('group=g&members=1&lag=time&win=1h', opening(q('group=g&members=1&lag=time&win=1h'))!), 'group=g&win=1h&lu=group:g');
  assert.equal(after('group=g&members=0', opening(q('group=g&members=0'))!), 'group=g');
  assert.equal(after('members=1&family=f', opening(q('members=1&family=f'))!), 'family=f');
  assert.equal(after('group=g&members=1&lu=topic:t', opening(q('group=g&members=1&lu=topic:t'))!), 'group=g&lu=topic:t');
  assert.equal(opening(q('level=topics&q=a&trouble=1&unread=1&nature=app&at=1&win=1h&vs=2&play_from=1&play_to=2')), null);
});

test('end to end: view=path is its own axis, with the names of the zoom, the brokers and the member', () => {
  assert.equal(readAddress(q('view=path')).axis, 'path');
  assert.equal(readAddress(q('view=path&topic=t')).axis, 'path');
  assert.deepEqual(readAddress(q('view=path&broker=1,2&topic=t')).zoom, { topic: 't', broker: '1,2' });
  assert.deepEqual(readAddress(q('view=path&member=g/c-1&group=g')).zoom, { group: 'g', member: 'g/c-1' });
  // `/flow` alone stays the axis Family.
  assert.equal(readAddress(q('')).axis, 'family');
  // A member and a rack are objects of the drawing; a rack is only drawn by broker and end to end.
  assert.deepEqual(readAddress(q('view=path&lu=member:g/c-1')).lu, { kind: 'member', name: 'g/c-1' });
  assert.deepEqual(readAddress(q('view=path&lu=rack:par1-a')).lu, { kind: 'rack', name: 'par1-a' });
  assert.equal(readAddress(q('level=topics&lu=rack:par1-a')).lu, null);
});

test('end to end: choosing the axis keeps the zoom, leaving it drops the member', () => {
  assert.equal(after('topic=t&level=topics', chooseAxis('path')), 'topic=t&view=path');
  assert.equal(after('view=path&topic=t&member=g/c', chooseAxis('topic')), 'topic=t&level=topics');
  assert.equal(after('view=path&lu=member:g/c', chooseAxis('broker', { kind: 'member', name: 'g/c' })), 'view=physical');
  assert.equal(after('view=path&member=g/c&topic=t', chooseAxis('family')), '');
  assert.equal(after('view=path&member=g/c&topic=t', removeZoom(q('view=path&member=g/c&topic=t'))), 'view=path&member=g/c');
  assert.equal(after('view=path&topic=t&member=g/c', removeZoom(q('view=path&topic=t&member=g/c'))), 'view=path&topic=t');
});

test('end to end: what a choice asks for a second reading, nothing when the zoom is already it', () => {
  assert.deepEqual(fineParams({ kind: 'topic', name: 't' }, null), { topic: 't' });
  assert.deepEqual(fineParams({ kind: 'group', name: 'g' }, { topic: 't' }), { topic: 't', group: 'g' });
  assert.deepEqual(fineParams({ kind: 'topic', name: 't' }, { family: 'f' }), { family: 'f', topic: 't' });
  assert.deepEqual(fineParams({ kind: 'broker', name: '3' }, { member: 'g/c' }), { member: 'g/c', broker: '3' });
  assert.equal(fineParams({ kind: 'group', name: 'g' }, { group: 'g', member: 'g/c' }), null);
  assert.deepEqual(fineParams({ kind: 'group_family', name: 'gf' }, null), { group_family: 'gf' });
  assert.deepEqual(fineParams({ kind: 'family', name: 'f' }, null), { family: 'f' });
  assert.deepEqual(fineParams({ kind: 'broker', name: '3' }, null), { broker: '3' });
  assert.deepEqual(fineParams({ kind: 'member', name: 'g/c' }, null), { member: 'g/c' });
  assert.deepEqual(fineParams({ kind: 'rack', name: 'r' }, null, [4, 2, 3]), { broker: '2,3,4' });
  assert.equal(fineParams({ kind: 'rack', name: 'r' }, null, []), null);
  assert.equal(fineParams({ kind: 'topic', name: 't' }, { topic: 't' }), null);
  assert.equal(fineParams({ kind: 'broker', name: '3' }, { broker: '3' }), null);
});

test('end to end: every name of the address counts, the other axes keep the most precise one', () => {
  const z = (s: string) => readAddress(q(s)).zoom;
  assert.deepEqual(z('view=path&family=F&group=G'), { family: 'F', group: 'G' });
  assert.deepEqual(z('view=path&topic=t&member=g/c'), { topic: 't', member: 'g/c' });
  assert.deepEqual(z('view=path&family=F&group_family=H&topic=t&group=G&broker=1'), { family: 'F', group_family: 'H', topic: 't', group: 'G', broker: '1' });
  assert.deepEqual(z('view=physical&family=F&group=G'), { group: 'G' });
  const s = 'view=path&family=F&group=G';
  assert.equal(after(s, removeZoom(q(s))), 'view=path&family=F');
});
