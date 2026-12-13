// Unit tests of the main cause of a cluster: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { mainCause } from '../src/lib/fleetCause.ts';
import type { FleetLine } from '../src/lib/api/home.ts';

const line = (id: string, severity: string, cls: 'problem' | 'risk' = 'problem') => ({ id, severity, class: cls }) as unknown as FleetLine;

test('nothing open, no cause', () => {
  assert.equal(mainCause([]), undefined);
  assert.equal(mainCause(undefined), undefined);
});

test('high outranks medium and low, whatever the order given', () => {
  assert.equal(mainCause([line('a', 'info'), line('b', 'warn'), line('c', 'severe')])?.id, 'c');
});

test('on a tie the first given is kept', () => {
  assert.equal(mainCause([line('a', 'warn'), line('b', 'warn')])?.id, 'a');
});

test('a problem, even low, outranks a risk to come; a risk alone is the cause', () => {
  assert.equal(mainCause([line('r', 'severe', 'risk'), line('p', 'info')])?.id, 'p');
  assert.equal(mainCause([line('r', 'warn', 'risk')])?.id, 'r');
});
