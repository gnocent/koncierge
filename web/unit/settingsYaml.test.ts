// Where each cluster or team starts in the text of a section: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { holder, parts } from '../src/pages/settings/yamlParts.ts';

test('each item of the list by its name, else its id, with its first line', () => {
  const text = 'clusters:\n  # one\n  - id: a\n    connect:\n      - name: sink\n  - {id: b, name: "B"}\n  - name: c\n    id: "c-1" # kept\n';
  assert.deepEqual(parts(text), [{ name: 'a', line: 3 }, { name: 'B', line: 6 }, { name: 'c', line: 7 }]);
  assert.deepEqual(parts('teams:\n- name: payments\n  topics: [x]\n'), [{ name: 'payments', line: 2 }]);
  assert.deepEqual(parts(''), []);
});

test('the item that holds a line', () => {
  const list = [{ name: 'a', line: 3 }, { name: 'b', line: 6 }];
  assert.deepEqual([1, 3, 5, 6, 90].map((n) => holder(list, n)), [-1, 0, 0, 1, 1]);
});
