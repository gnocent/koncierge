// The head of the tab Description of a broker: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { BrokerFlow } from '../src/lib/api/brokerFlow';
import type { BrokerDetail } from '../src/lib/api/home';
import { apartOf, topline, type TopInput, type Words } from '../src/pages/broker/description/top.ts';

const said = (key: string, a?: unknown, b?: unknown) => `${key} ${JSON.stringify(typeof a === 'number' ? { n: a, ...(b as object) } : (a ?? {}))}`;
const words = { t: said, tn: said, bytes: (n: number) => `${n}B`, pct: (n: number) => `${n}%`, num: String, since: String } as unknown as Words;
const flow = (more: Partial<BrokerFlow> = {}) => ({
  at: 1, live: true, racks: ['a'], by: 'topic', groups: [], disk_limits: { warn: 85, bad: 95 },
  produced: { bytes: 100, estimated: false, partial: false }, read: { bytes: 90, estimated: true, partial: true },
  rows: [{ name: 't', leads: 2, copies: 1, share: 99 }],
  disks: [{ dir: '/d1', total: 100, used: 32 }], ...more,
}) as BrokerFlow;
const broker = (more: Partial<BrokerDetail> = {}) => ({
  replicas: 3, leaders: 2, followers: 1, lost: false, items: [{ topic: 't' }, { topic: 'u' }, { topic: 't' }],
  identity: { source: 'advertised', inter: 'R', listeners: [{ name: 'C', port: 9094, protocol: 'PLAINTEXT' }, { name: 'R', port: 19094, protocol: 'PLAINTEXT' }] }, ...more,
}) as unknown as BrokerDetail;
const top = (more: Partial<TopInput> = {}) => topline({ flow: flow(), broker: broker(), peers: 11, version: '4.0', settings: { apart: 0, waiting: 0 }, words, ...more });
const values = (r: ReturnType<typeof top>) => r.items.map((i) => i.valeur);

test('a broker in place: a neutral answer and five figures', () => {
  const { verdict, items } = top();
  assert.equal(verdict.niveau, 'note');
  assert.match(verdict.nom, /topics \{"n":2\}, .*partitions \{"n":3\}/);
  assert.deepEqual(values({ verdict, items }), ['100B/s', '99%', '32%', 'Kafka 4.0 ↗', 'bdesc.top.clear {}']);
  assert.match(items[0].libelle, /written .*atLeast .*≈ 90B\/s/);
  assert.match(items[4].libelle, /clientsBrokers .*9094.*19094/);
});

test('a floor says « at least », « ≥ » when narrow', () => {
  const f = flow({ produced: { bytes: 7, partial: true }, rows: [{ name: 't', leads: 1, copies: 0, bytes: 5, partial: true }] });
  assert.match(top({ flow: f }).items[1].valeur, /atLeast .*5B/);
  assert.equal(top({ flow: f, narrow: true }).items[0].valeur, '≥ 7B/s');
});

test('the bubble of the traffic says what is measured and what is reckoned', () => {
  const said = (f: Parameters<typeof flow>[0]) => top({ flow: flow(f) }).items[0].bulle;
  assert.equal(said({ produced: { bytes: 7 }, read: { bytes: 3, estimated: true } }), 'broker.tip.exact {} broker.tip.estimatedRead {}');
  assert.equal(said({ produced: { bytes: 7, estimated: true }, read: undefined }), 'broker.tip.estimated {}');
});

test('what is not measured is a dash, never 0', () => {
  const r = top({ flow: flow({ produced: undefined, read: undefined, rows: [{ name: 't', leads: 1, copies: 0 }], disks: undefined }), version: undefined, broker: broker({ identity: undefined }) });
  assert.deepEqual(values(r), ['—', '—', '—', '—', 'bdesc.top.unread {}']);
});

test('a silent broker: its topics take a place, the encryption leaves; a lost one is red', () => {
  const mute = top({ broker: broker({ stale_since: 5 }) });
  assert.equal(mute.verdict.niveau, 'warn');
  assert.deepEqual(mute.items.map((i) => i.id), ['topics', 'traffic', 'share', 'disk', 'version']);
  assert.equal(top({ broker: broker({ lost: true }) }).verdict.niveau, 'bad');
  const aside = top({ broker: broker({ lost: true, fenced: true }) }).verdict;
  assert.deepEqual([aside.niveau, aside.nom, aside.texte], ['bad', 'hbroker.fenced {}', 'hbroker.fencedWhat {}']);
});

test('an empty broker, settings apart, the fullest of the disks', () => {
  const empty = top({ flow: flow({ rows: [] }), broker: broker({ replicas: 0, leaders: 0, followers: 0, items: [] }), settings: { apart: 2, waiting: 1 } });
  assert.equal(empty.items[0].valeur, '0');
  assert.match(empty.items.find((i) => i.id === 'version')!.libelle, /apart .*"n":3/);
  const two = top({ flow: flow({ disks: [{ dir: 'a', total: 100, used: 10 }, { dir: 'b', total: 200, used: 190, level: 'bad' }] }) }).items[2];
  assert.deepEqual([two.valeur, two.niveau], ['95%', 'bad']);
});

test('what sets it apart: the first rule that applies', () => {
  const of = (more: Partial<TopInput> & { cell?: { times?: number; uneven: boolean }; stateTimes?: number } = {}) =>
    apartOf({ flow: flow(), broker: broker(), words, ...more });
  assert.equal(of({ broker: broker({ stale_since: 5 }) })?.text, 'bdesc.apart.lastAnswer {}');
  assert.equal(of({ flow: flow({ disks: [{ dir: 'a', total: 100, used: 92, level: 'warn' }] }) })?.value, '92%');
  assert.deepEqual([of({ cell: { times: 9.6, uneven: true } })?.value, of({ cell: { times: 9.6, uneven: true } })?.niveau], ['bdesc.apart.times {"n":"9"}', 'warn']);
  assert.equal(of({ cell: { times: 0.8, uneven: false } })?.niveau, undefined);
  assert.equal(of(), null);
});

test('a silent broker says of when its rates are, and nothing is « estimated » for what its agent measured', () => {
  const mute = broker({ stale_since: 5 });
  assert.equal(top({ flow: flow({ rates_at: 3 }), broker: mute }).verdict.texte, 'bdesc.top.muteRates {"time":"5","rates":"3"}');
  assert.equal(top({ flow: flow({ rates_at: 3, rates: 'not_kept' }), broker: mute }).verdict.texte, 'bdesc.top.muteSince {"time":"5"}');
});

test('what sets its network apart from its peers is said before its ports, the whole of it in the bubble', () => {
  const net = (odd: string[] | undefined, source = 'advertised') => top({ broker: broker({ identity: { ...(broker().identity as object), source, ...(odd ? { odd } : {}) } as never }) }).items[4];
  for (const [kind, key] of [['domain', 'oddDomain'], ['address', 'oddAddress'], ['port', 'oddPort'], ['listeners', 'oddListeners']]) {
    const it = net([kind]);
    assert.deepEqual([it.testid, it.valeur, it.libelle, it.bulle], ['broker-identity-odd', 'bdesc.top.clear {}', `bdesc.top.${key} {}`, `identity.tile.${kind} {}`]);
  }
  assert.equal(net(['domain', 'port']).bulle, 'identity.tile.domain {}, identity.tile.port {}');
  // Its protocols are not read, its addresses are: the difference is said all the same.
  assert.deepEqual([net(['port'], 'collected').valeur, net(['port'], 'collected').libelle], ['bdesc.top.unread {}', 'bdesc.top.oddPort {}']);
  assert.equal(net(undefined).testid, 'broker-description-listeners');
});
