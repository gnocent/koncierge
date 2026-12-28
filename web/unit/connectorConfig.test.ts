// The settings of one connector: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { MASK, rawSettings, settings } from '../src/pages/connector/config.ts';

const words = { t: ((k: string) => k) as never };
const config = { name: 'c', 'tasks.max': '2', topics: 'a', 's3.bucket.name': 'b', 'format.class': 'F', 'aws.secret.access.key': 'xyz', 'connection.password': '${file:/x:pw}' };
const of = (type: 'sink' | 'source') => settings({ config, type, causes: [{ task: 0, code: 'target_missing', exception: '', rank: 1, line: '', setting: 's3.bucket.name', gestures: [] }], words });

test('the families, the faulty setting, the converters taken from the workers', () => {
  const by = Object.fromEntries(of('sink').map((g) => [g.family, g.entries.map((e) => e.key)]));
  assert.deepEqual(by, { reads: ['topics'], writes: ['connection.password', 's3.bucket.name'], form: ['format.class', 'value.converter', 'key.converter'], runs: ['name', 'tasks.max'], other: ['aws.secret.access.key'] });
  assert.deepEqual(of('sink')[1].entries.map((e) => e.hot), [false, true]);
  assert.deepEqual(of('source').slice(0, 2).map((g) => [g.family, g.entries.map((e) => e.key)]), [['reads', ['connection.password', 's3.bucket.name']], ['writes', ['topics']]]);
});

test('a secret is masked, a reference is shown, in the families and in the raw text', () => {
  const all = of('sink').flatMap((g) => g.entries);
  assert.equal(all.find((e) => e.key === 'aws.secret.access.key')!.shown, MASK);
  assert.equal(all.find((e) => e.key === 'connection.password')!.shown, '${file:/x:pw}');
  assert.ok(!rawSettings(config).includes('xyz') && rawSettings(config).includes('${file:/x:pw}'));
});
