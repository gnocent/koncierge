// The head of the tab Settings of a broker: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { BrokerSetting, BrokerSettings, ConfigGaps } from '../src/lib/api/home';
import { topline, type Input, type Words } from '../src/pages/broker/settings/top.ts';

const said = (key: string, a?: unknown, b?: unknown) => `${key} ${JSON.stringify(typeof a === 'number' ? b : (a ?? {}))}`;
const words = { t: said, tn: said, num: String, clock: String, date: String } as unknown as Words;
const settings = (more: Partial<BrokerSettings> = {}): BrokerSettings => ({ at: 9, live: true, read_at: 8, counts: { same: 3, default: 100 }, complete: true, settings: [], ...more });
const gaps = (compared = [1, 2, 3]): ConfigGaps => ({ at: 9, live: true, tracked: 30, brokers: compared.length, compared, gaps: [] });
const read = (more: Partial<Input> = {}) => topline({ id: 3, settings: settings(), gaps: gaps(), failed: false, words, ...more });
const row = (state: BrokerSetting['state'], key = 'k', more: Partial<BrokerSetting> = {}): BrokerSetting => ({ key, domain: 'broker', state, held: [{ value: 'a', brokers: [1, 2] }, { value: 'b', brokers: [3] }], ...more });

test('set like the others only when the broker was compared to some', () => {
  assert.equal(read()!.verdict.niveau, 'ok');
  assert.equal(read({ gaps: undefined })!.verdict.niveau, 'mute');
  assert.equal(read({ gaps: gaps([1, 2]) })!.verdict.niveau, 'mute');
  assert.match(read({ gaps: gaps([3]) })!.verdict.nom, /alone/);
  assert.match(read({ settings: settings({ live: false, complete: false, unsure: ['k'] }) })!.verdict.nom, /partial/);
});

test('not read is never « no difference »', () => {
  assert.equal(read({ settings: undefined }), null);
  assert.equal(read({ settings: undefined, failed: true })!.verdict.niveau, 'mute');
  const refused = read({ settings: settings({ read_at: undefined, failed: { reason: 'denied', at: 7 } }) })!;
  assert.match(refused.verdict.texte, /refused/);
  // A refusal says which account was refused; another failure has nothing to say of it.
  assert.deepEqual(refused.items.map((i) => i.id), ['read', 'account']);
  const away = read({ settings: settings({ read_at: undefined, failed: { reason: 'unreachable', at: 7 } }) })!;
  assert.deepEqual(away.items.map((i) => i.valeur), ['—']);
});

test('one setting waiting, then several apart', () => {
  const one = read({ settings: settings({ counts: { waiting: 1 }, settings: [row('waiting', 'k', { waits_since: 5 })] }) })!;
  assert.match(one.verdict.nom, /top\.waiting/);
  assert.match(one.verdict.texte, /waitingSince/);
  const two = read({ settings: settings({ counts: { waiting: 1, apart: 1 }, settings: [row('apart', 'a'), row('waiting', 'b')] }) })!;
  assert.match(two.verdict.nom, /top\.apart/);
  assert.deepEqual(two.items.map((i) => i.id), ['waiting', 'same', 'default', 'read']);
});

test('another broker apart: like the majority, and who differs', () => {
  const g = { ...gaps([1, 2, 3, 4, 5, 6]), gaps: [{ key: 'log.retention.hours', majority: '168', differ: [5, 1, 2, 4].map((broker) => ({ broker, value: '72' })) }] };
  const got = read({ gaps: g })!;
  assert.deepEqual([got.verdict.niveau, /top\.majority/.test(got.verdict.nom), /top\.differ.*1, 2, 4 bset\.top\.andMore/.test(got.verdict.texte)], ['note', true, true]);
  assert.match(got.items.find((i) => i.id === 'same')!.libelle, /setMajority/);
});

test('at the default of its release while another differs: neither the majority nor « the same »', () => {
  const g = { ...gaps([1, 2, 3, 9]), gaps: [{ key: 'k', majority: '1', differ: [{ broker: 9, value: '8' }], at_default: [{ broker: 3, value: '2' }] }] };
  const got = read({ gaps: g })!;
  assert.equal(got.verdict.niveau, 'note');
  assert.match(got.verdict.nom, /bset\.top\.release/);
  assert.match(got.verdict.texte!, /bset\.top\.differ/);
});

test('without a comparison of this broker, the settings set are not said « the same »', () => {
  const label = (more: Partial<Input>) => read(more)!.items.find((i) => i.id === 'same')!.libelle;
  for (const g of [undefined, gaps([1, 2]), gaps([3])]) assert.match(label({ gaps: g }), /bset\.top\.setOnly/);
  assert.match(label({ gaps: undefined, settings: settings({ live: false }) }), /bset\.top\.keptOnly/);
  assert.match(label({}), /bset\.top\.set /);
});

test('a comparison over no tracked setting is not said « the same »', () => {
  assert.match(read({ gaps: { ...gaps(), tracked: 0 } })!.verdict.nom, /bset\.top\.notCompared/);
});

test('a right refused after a reading is still named', () => {
  const late = read({ settings: settings({ right: 'DescribeConfigs', failed: { reason: 'denied', at: 7 } }) })!;
  assert.match(late.items.at(-1)!.bulle!, /DescribeConfigs/);
});
