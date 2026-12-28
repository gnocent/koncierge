// The verdict and the figures at the head of the Activity tab of a broker, a machine and a rack, one case after the other: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { topline } = await import('../src/pages/through/top.ts');
const { fr, en } = await import('../src/lib/i18n/through.ts');
const { fr: hbroker } = await import('../src/lib/i18n/healthBroker.ts');

const say = (catalogue: Record<string, string>) => {
  const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? key);
  return { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { ...vars, n }) } as never;
};
const plain = (v: unknown) => String(v).replace(/\s/g, ' ');

const TO = Date.UTC(2026, 11, 23, 12);
const FROM = TO - 4 * 3_600_000;
const K = 1024;
const answer = (o: object = {}, flow: object = {}) => ({ at: TO, live: true, from: FROM, to: TO, cols: 4, flow: { written: [K, K, K, K], read: [K, K, K, K], copied: [], estimated: false, ...flow }, ...o }) as never;
const top = (o: object = {}, words = say(fr)) => topline({ scope: 'broker', name: '3', words, answer: answer(), ...o } as never);
const head = (r: ReturnType<typeof top>) => [r.verdict.niveau, plain(r.verdict.nom), plain(r.verdict.texte)];
const topic = (key: string, more: object = {}) => ({ key, kind: 'topic', share: 0.5, written: [K], ...more });

test('lost and silent come first', () => {
  const gone = top({ lost: { since: TO - 3_600_000 } }).items;
  assert.deepEqual(['written', 'read'].map((id) => gone.find((t) => t.id === id)?.libelle), ['écrit', 'lu']);
  assert.deepEqual(head(top({ lost: { since: TO - 3_600_000 } })), ['bad', 'Perdu depuis 11:00', 'ses leaders sont passés à d’autres']);
  assert.deepEqual(head(top({ scope: 'rack', lost: { since: null } })), ['bad', 'Rack perdu', '']);
  assert.deepEqual(head(top({ mute: TO - 3_600_000, answer: answer({}, { written: [K, null, null, null] }) })), ['warn', 'Ne répond plus', 'depuis 11:00 : débits pas collectés']);
  // Set aside by the controller and still running: never said lost.
  assert.deepEqual(head(top({ lost: { since: TO - 3_600_000, fenced: true } }, say({ ...fr, ...hbroker }))), ['bad', 'Isolé depuis 11:00', 'en marche, écarté du cluster']);
  const brokers = [{ id: 11, machine: 'm', leaders: 1, written: [K], estimated: true, mute_since: TO - 3_600_000 }];
  assert.deepEqual(head(top({ scope: 'machine', answer: answer({ brokers }) })), ['warn', 'Broker 11 muet', 'depuis 11:00 : débits estimés']);
});

test('one topic out of its usual is named, several are counted', () => {
  const one = answer({ topics: { total: 1, rows: [topic('orders', { odd_since: FROM + 3_600_000, ratio: 6 })] } });
  assert.deepEqual(head(top({ answer: one })), ['warn', 'orders s’emballe', '6 fois son habitude']);
  const three = answer({ topics: { total: 3, rows: [topic('orders', { odd_since: FROM + 3_600_000, ratio: 6 })], others: { odd: { n: 2, topic: 'x', ratio: 3 } } } });
  assert.deepEqual(head(top({ answer: three })), ['warn', '3 topics s’emballent', 'orders : 6 fois son habitude']);
  assert.equal(head(top({ answer: three }, say(en)))[1], '3 topics take off');
});

test('a stopped group that takes a twentieth of what was read at least', () => {
  const groups = { total: 2, late: 1, stopped: 1, rows: [{ name: 'g', stopped_at: FROM + 2 * 3_600_000, read: [K, K, 0, 0] }] };
  assert.deepEqual(head(top({ answer: answer({ groups }, { read: [K, K, K / 2, K / 2] }) })), ['warn', 'Sert 50 % de moins', 'depuis 10:00 : 1 consumer group arrêté']);
});

test('« as usual » is never said without a usual, and never green', () => {
  assert.deepEqual(head(top()), ['note', 'Débit régulier', 'habitude pas encore connue']);
  assert.deepEqual(head(top({ answer: answer({}, { written: [null, null, null, null] }) })), ['mute', 'Débit inconnu', 'pas collecté']);
  const usual = { usual: { written: [K, K, K, K] }, ratio: 1.1 };
  assert.deepEqual(head(top({ answer: answer({}, usual) })), ['note', 'Comme d’habitude', 'à cette heure']);
  // From a quarter away, the words of a topic: « as usual » would deny the figures beside it.
  assert.deepEqual(head(top({ answer: answer({}, { ...usual, ratio: 1.68 }) })), ['note', 'Plus que d’habitude', 'écrit, +68 % sur 1 h']);
  // Long columns: the ratio is that of the last one, longer than an hour.
  assert.equal(head(top({ answer: { ...answer({}, { ...usual, ratio: 1.68 }), from: TO - 8 * 3_600_000 } }))[2], 'écrit, +68 % sur 2 h');
  // What else stands out is said all the same.
  const both = top({ answer: answer({}, { ...usual, ratio: 1.68 }), times: 9 });
  assert.deepEqual([head(both)[1], head(both)[2], both.health], ['Plus que d’habitude', 'et 9 fois ses voisins', true]);
  assert.equal(head(top({ answer: answer({}, { ...usual, ratio: 0.7 }), times: 9 }))[2], 'mais 9 fois ses voisins');
  assert.deepEqual(head(top({ answer: answer({}, { ...usual, ratio: 0.7 }) })), ['note', 'Moins que d’habitude', 'écrit, −30 % sur 1 h']);
  assert.equal(head(top({ answer: answer({}, { ...usual, ratio: 1.24 }) }))[1], 'Comme d’habitude');
  const far = top({ answer: answer({}, usual), times: 9 });
  assert.deepEqual([head(far)[2], far.health], ['mais 9 fois ses voisins', true]);
  assert.deepEqual(head(top({ answer: answer({}, { ...usual, ratio: 6 }) })), ['warn', '6 fois son habitude', '1 Kio/s d’ordinaire à cette heure']);
  assert.equal(head(top({ answer: answer({}, { ...usual, ratio: 0.4 }) }))[1], 'Bien moins que d’habitude');
});

test('figures: a partial sum is « au moins », an estimate « ≈ », an unknown a dash', () => {
  const r = top({ answer: answer({ topics: { total: 2, rows: [topic('a', { share: 0.99 })] }, groups: { total: 9, late: 3, stopped: 0 } }, { partial: true, estimated: true, read: undefined, read_unknown: 'rack_aware' }), disks: [{ id: 3, cells: [K, 3 * K], now: 3 * K, total: null }] });
  assert.deepEqual(r.items.map((i) => [plain(i.valeur), i.libelle]), [
    ['≥ 1 Kio/s', 'écrits, habitude inconnue'],
    ['–', 'lus'],
    ['99 %', 'sur un seul topic'],
    ['3 sur 9', 'consumer groups en retard'],
    ['+2 Kio', 'sur le disque en 4 h'],
  ]);
  assert.ok(r.items[1].indisponible && r.items[1].bulle);
});

test('a machine says its busiest broker, a rack its part against what is expected, a rack alone none', () => {
  const broker = (id: number, v: number) => ({ id, machine: 'm', leaders: 1, written: [v], estimated: false });
  const brokers = [broker(1, K), broker(2, K), broker(3, 6 * K), broker(4, K)];
  const usual = { usual: { written: [K, K, K, K] }, ratio: 1 };
  const m = top({ scope: 'machine', name: 'm', answer: answer({ brokers }, usual) });
  assert.deepEqual([head(m)[2], plain(m.items[2].valeur), plain(m.items[2].libelle)], ['mais ses brokers sont inégaux', 'broker 3 : 67 %', 'et 25 % à parts égales']);
  const racks = { state: 'ok', expected: 0.33, rows: [{ name: 'r', share: [0.68] }] };
  const rack = top({ scope: 'rack', name: 'r', answer: answer({ brokers, racks, crossing: { sent: [K] } }, usual) });
  assert.deepEqual([head(rack)[2], rack.items.map((i) => i.id).join()], ['mais 2,1 fois sa part du cluster', 'part,written,copies,broker']);
  assert.equal(top({ scope: 'rack', name: 'r', answer: answer({ brokers, racks: { state: 'alone' } }) }).items[0].id, 'written');
  // No broker to name: nothing is written, said only when it is measured.
  const last = (l: object[]) => plain(top({ scope: 'rack', name: 'r', answer: answer({ brokers: l, racks, crossing: { sent: [K] } }, usual) }).items.at(-1)!.libelle);
  assert.equal(last([broker(1, 0), broker(2, 0)]), 'rien n’est écrit ici');
  assert.equal(last([broker(1, 0), { ...broker(2, 0), written: [null] }]), 'par un seul broker');
});

test('less served: the stopped groups must have read a twentieth of it, and all of them are counted', () => {
  const groups = (read: number[]) => ({ total: 40, late: 40, stopped: 40, rows: [{ name: 'g', stopped_at: FROM + 2 * 3_600_000, read }] });
  const low = { read: [K, K, K / 2, K / 2] };
  assert.equal(head(top({ answer: answer({ groups: groups([1, 1, 0, 0]) }, low) }))[1], 'Débit régulier');
  assert.equal(head(top({ answer: answer({ groups: groups([K, K, 0, 0]) }, low) }))[2], 'depuis 10:00 : 40 consumer groups arrêtés');
});

test('a usual of nothing is a usual; a last hour that is not measured is unknown', () => {
  const usual = { usual: { written: [0, 0, 0, 0] } };
  assert.deepEqual(head(top({ answer: answer({}, usual) })), ['warn', 'Écrit hors de son habitude', 'rien d’ordinaire à cette heure']);
  assert.equal(head(top({ answer: answer({}, { usual: { written: [K, K, K, K] } }) }))[1], 'Débit inconnu');
});

test('a long name goes under; a topic the server judges out of its usual counts without a date', () => {
  const one = (more: object) => head(top({ answer: answer({ topics: { total: 1, rows: [topic('marketing.campaign-events.v1', { ratio: 2.4, odd: { n: 1 }, ...more })] } }) }));
  assert.deepEqual(one({}), ['warn', '1 topic s’emballe', 'marketing.campaign-events.v1, 2,4 fois son habitude']);
  const since = top({ answer: answer({ topics: { total: 1, rows: [topic('marketing.campaign-events.v1', { ratio: 2.4, odd_since: FROM })] } }) });
  assert.equal(plain(since.verdict.bulle), 'déjà avant 08:00');
});

test('the first topic is the one the server names; with sizes unknown the part is of the known rates', () => {
  const r = top({ answer: answer({ topics: { total: 9, unsized: 1, first: { kind: 'topic', key: 'big', share: 0.6 }, rows: [topic('small', { share: 0.03 })] } }) });
  assert.deepEqual([plain(r.items[2].valeur), r.items[2].libelle], ['60 %', 'sur un topic, débits connus']);
});

test('consumer groups that cannot be read are not counted', () => {
  const r = top({ answer: answer({ groups: { total: 5, late: 0, stopped: 0, rows: [{ name: 'g' }] } }) });
  assert.deepEqual([r.items[3].valeur, r.items[3].libelle], ['pas lisibles', 'consumer groups']);
});

test('a broker that leads nothing: nobody reads there, not « 0 out of 0 »', () => {
  const tiles = top({ answer: answer({ groups: { total: 0, late: 0 } }) }).items;
  const it = tiles.find((i) => i.id === 'groups')!;
  assert.deepEqual([plain(it.valeur), plain(it.libelle)], ['aucun', 'consumer group à servir']);
});
