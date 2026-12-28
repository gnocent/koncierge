import assert from 'node:assert/strict';
import { test } from 'node:test';
import { chosenVersion, openDraft, windowLane, trialOf, nounOf, type SectionChange } from '../src/pages/settings/facts.ts';

const v = (id: number, changes: Partial<SectionChange>[] = []) => ({ id, changes: changes as SectionChange[] });

test('a version out of the list is the one read, or none: never another', () => {
  const list = [v(9), v(8), v(7)];
  assert.equal(chosenVersion(list, undefined, undefined)?.id, 8);
  assert.equal(chosenVersion(list, 7, undefined)?.id, 7);
  assert.equal(chosenVersion(list, 3, undefined), undefined);
  assert.equal(chosenVersion(list, 3, v(8)), undefined);
  assert.equal(chosenVersion(list, 3, v(3))?.id, 3);
});

test('a draft keeps the version it was started from', () => {
  const from = { base_version: 4, text: 'a' };
  const read = { base_version: 5, text: 'b' };
  assert.deepEqual(openDraft(undefined, read), { loaded: read, text: 'b', stale: false });
  assert.deepEqual(openDraft({ text: 'mine', from }, read), { loaded: from, text: 'mine', stale: true });
  assert.deepEqual(openDraft({ text: 'mine', from: read }, read), { loaded: read, text: 'mine', stale: false });
});

test('a try announces a version only when it would make one', () => {
  const s = [{ status: 'changed' }, { status: 'unchanged' }];
  assert.equal(trialOf(null), undefined);
  assert.equal(trialOf({ can_apply: false, sections: s }), 'refused');
  assert.equal(trialOf({ can_apply: false }), 'refused');
  assert.equal(trialOf({ can_apply: true, changed: [], sections: s }), 0);
  assert.equal(trialOf({ can_apply: true, changed: ['teams'], sections: s }), 1);
});

test('the lane of an old column follows the versions after it, not the section of today', () => {
  const made = { section: 'alerts', status: 'added' } as SectionChange;
  const gone = { section: 'alerts', status: 'removed' } as SectionChange;
  const list = [v(5, [made]), v(4), v(3), v(2)];
  assert.deepEqual(windowLane(list, 2, 2, 'alerts', true), [false, false]);
  assert.deepEqual(windowLane([v(5, [gone]), v(4), v(3)], 1, 2, 'alerts', false), [true, true]);
  assert.deepEqual(windowLane(list, 0, 4, 'alerts', true), [false, false, false, true]);
});

test('what masking and alerts hold is not all rules', () => {
  assert.equal(nounOf('masking'), 'settings');
  assert.equal(nounOf('alerts'), 'settings');
});
