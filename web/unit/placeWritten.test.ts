// What a broker, a machine or a rack receives is « written »: « produced » stays to a topic and a consumer group.
import assert from 'node:assert/strict';
import { test } from 'node:test';

const { fr, en } = await import('../src/lib/i18n/placeBoard.ts');
const KEYS = ['producedSaid', 'legend.inNow', 'legend.in', 'legend.made', 'x.produced', 'x.producedHead', 'produced', 'producedMsgs', 'producedBytes', 'col.in', 'side.rates', 'time.up'];

test('the map and the Description of a place say « written »', () => {
  for (const key of KEYS) {
    assert.match((fr as Record<string, string>)[`pb.${key}`]!, /écrit/i, key);
    assert.match((en as Record<string, string>)[`pb.${key}`]!, /written/i, key);
  }
});

test('the consumer groups of a rack and of a machine are counted late, as Santé counts them', () => {
  assert.equal((fr as Record<string, string>)['pb.place.ofWhich'], 'dont {n} en retard');
  assert.equal((en as Record<string, string>)['pb.place.ofWhich'], '{n} of them late');
});
