// The address of the tab Description of a broker: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { luParam, readAddress, translate } from '../src/pages/broker/description/address.ts';

const q = (s: string) => new URLSearchParams(s);

test('`lu` is read and written back; an unknown value is ignored', () => {
  for (const v of ['topic:a.b', 'family:orders', 'group:connect-s3:x', 'disk:/var/lib/kafka/d1']) assert.equal(luParam(readAddress(q(`lu=${v}`)).lu), v);
  for (const v of ['partition:a/0', 'topic:', 'nope', '']) assert.equal(readAddress(q(`lu=${v}`)).lu, null);
});

test('the folded block of the old screen leaves the address', () => {
  assert.deepEqual(translate(q('flow=1')), { flow: null });
  assert.equal(translate(q('at=5&dir=x')), null);
});
