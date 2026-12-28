// The verdict, the figures and the pills of the History tab of a broker: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { BrokerChange, BrokerChanges } from '../src/lib/api/health.ts';
import type { TopInput } from '../src/pages/broker/past/top.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { topline, lostOf, readTimes } = await import('../src/pages/broker/past/top.ts');
const { pillsOf, changeSay } = await import('../src/pages/broker/past/pills.ts');
const { fr } = await import('../src/lib/i18n/brokerPast.ts');

const catalogue = fr as Record<string, string>;
const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? `?${key}`);
const words = { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { n, ...vars }) } as never;

const H = 3_600_000;
const GIB = 1024 ** 3;
const ends = (now: number | null, was = now, most = now) => ({ was, now, most });
const answer = (changes: BrokerChange[] = [], over: Partial<BrokerChanges> = {}) => ({ changes, total: changes.length, counts: {}, window: {}, ...over }) as BrokerChanges;
const stop = (from: number, to?: number): BrokerChange => ({ id: `s${from}`, kind: 'stop', from, to, led: { count: 40, offline: 0 } });
const setting: BrokerChange = { id: 'c', kind: 'config', from: 2 * H, lines: [{ key: 'num.io.threads', old: '8', new: '16' }] };

const read = (over: Partial<TopInput> = {}) => {
  const top = topline({ changes: answer(), from: 0, to: 24 * H - 1000, lost: null, written: 2048, read: 1024, estimated: false, leaders: ends(12), replicas: ends(30), isr: ends(0), disk: ends(0.4), size: 100 * GIB, dir: null, limits: { warn: 0.8, bad: 0.95 }, words, ...over });
  return { ...top, said: `${top.verdict.niveau} | ${top.verdict.nom} | ${top.verdict.texte}`, by: Object.fromEntries(top.items.map((i) => [i.id, `${i.valeur} | ${i.libelle}`])) };
};

test('calm, and the five figures', () => {
  const r = read();
  assert.equal(r.said, 'ok | Rien ne l’a touché | ni arrêt, ni réglage, ni réplica en 24 h');
  assert.deepEqual(r.by, { written: '2 Kio/s | écrits, 1 Kio/s lus', leaders: '12 leaders | comme au début', replicas: '30 réplicas | aucun déplacé en 24 h', out: '0 réplica | hors ISR en 24 h', disk: '40 % | de son disque' });
});

test('a cluster collected for two hours says nothing of the 24', () => {
  const r = read({ began: 22 * H - 1000 });
  assert.equal(r.said, 'ok | Rien ne l’a touché | ni arrêt, ni réglage, ni réplica en 2 h');
  assert.deepEqual([r.by.replicas, r.by.out], ['30 réplicas | aucun déplacé en 2 h', '0 réplica | hors ISR en 2 h']);
  assert.equal(read({ began: -5 * H }).said, 'ok | Rien ne l’a touché | ni arrêt, ni réglage, ni réplica en 24 h');
});

test('not read, or not whole, is never calm, and unknown is a dash', () => {
  assert.equal(read({ changes: null }).said, 'mute | Historique non lu | ');
  assert.equal(read({ changes: answer([], { pending_from: H }) }).verdict.niveau, 'mute');
  assert.equal(read({ changes: answer([], { reach_from: H }) }).verdict.niveau, 'mute');
  const r = read({ written: null, leaders: ends(null), disk: ends(null) });
  assert.equal(r.by.written, '– | octets écrits');
  assert.equal(r.by.leaders, '– | menés');
  assert.equal(r.items[4].indisponible, true);
  assert.equal(read({ read: null, estimated: true }).by.written, '≈ 2 Kio/s | écrits, lu : pas mesuré');
});

test('changes are counted, at least when the reading stopped', () => {
  assert.equal(read({ changes: answer([setting]) }).said, 'mute | 1 changement en 24 h | à 02:00 : num.io.threads : 16');
  assert.equal(read({ changes: answer([setting, stop(3 * H, 3 * H + 840_000)], { partial: true }) }).said, 'mute | au moins 2 changements en 24 h | le dernier à 03:00 : arrêté 14 min');
});

test('lost speaks before the disk, the disk before the count', () => {
  const full: BrokerChange = { id: 'd', kind: 'disk', from: H, limit: 0.8 };
  assert.equal(read({ changes: answer([full]) }).said, 'warn | Son disque passe 80 % | à 01:00 ; rien d’autre ne l’a touché');
  const r = read({ changes: answer([full, stop(2 * H)]), lost: { since: 2 * H }, isr: ends(30, 0) });
  assert.equal(r.said, 'bad | Perdu depuis 02:00 | arrêté, pas revenu');
  assert.equal(r.by.leaders, '0 leader | au lieu de 40');
  assert.equal(r.items[3].niveau, 'bad');
});

test('what began on another day than the end of the period is said with its day', () => {
  const night = { from: 2 * H, to: 26 * H };
  assert.equal(read({ ...night, changes: answer([stop(H, 3 * H)]) }).said, 'mute | 1 changement en 24 h | le 01/01 à 01:00 : arrêté 2 h 00');
  assert.equal(read({ ...night, changes: answer([stop(25 * H, 25.5 * H)]) }).said, 'mute | 1 changement en 24 h | à 01:00 : arrêté 30 min');
  const gone = read({ ...night, changes: answer([stop(H)]), lost: { since: H } });
  assert.equal(gone.verdict.nom, 'Perdu depuis le 01/01 à 01:00');
  assert.equal(gone.by.written, 'rien | écrit ni lu depuis le 01/01 à 01:00');
});

test('the order of the server, newest first: the last threshold, the last stop, the last loss', () => {
  const disk = (from: number, limit: number): BrokerChange => ({ id: `d${from}`, kind: 'disk', from, limit });
  const lost: BrokerChange = { id: 'l', kind: 'stop', from: 14 * H, led: { count: 12, offline: 0 } };
  const list = [lost, disk(12 * H, 0.95), disk(10 * H, 0.85), stop(8 * H)];
  assert.equal(read({ changes: answer(list) }).verdict.nom, 'Son disque passe 95 %');
  assert.equal(read({ changes: answer(list), lost: { since: 14 * H } }).by.leaders, '0 leader | au lieu de 12');
  const older: BrokerChange = { id: 'o', kind: 'stop', from: 8 * H };
  assert.deepEqual(lostOf({ lost: true }, [lost, older]), { since: 14 * H });
});

test('absent at a past date is lost too; all back is said only when the return of the leaders is known', () => {
  assert.deepEqual(lostOf({ lost: true, stale_since: 5 * H }, []), { since: 5 * H });
  assert.equal(lostOf({ lost: true, fenced: true }, []), null);
  const back = stop(H, 2 * H);
  assert.equal(read({ changes: answer([back]), leaders: ends(10, 3) }).by.leaders, '10 leaders | au lieu de 40');
  assert.equal(read({ changes: answer([back]), leaders: ends(10) }).by.leaders, '10 leaders | au lieu de 40');
  assert.equal(read({ changes: answer([{ ...back, led_at: 3 * H }]), leaders: ends(40, 3) }).by.leaders, '40 leaders | tous revenus');
});

test('a stretch begun before the window is said before', () => {
  const isr: BrokerChange = { id: 'i', kind: 'isr', from: H, before: true, partitions_max: 3 };
  assert.match(read({ changes: answer([isr]) }).verdict.texte, /^avant 01:00 : /);
});

test('an old reading is never calm, and says its time', () => {
  const r = read({ stale: 3 * H });
  assert.equal(r.said, 'mute | Aucun changement vu | lecture de 03:00');
});

test('the disk that moved, its level on the limits given', () => {
  const r = read({ disk: ends(0.86, 0.5), dir: 'data-2' });
  assert.equal(r.by.disk, '86 % | du disque, +36 Gio');
  assert.equal(r.items[4].niveau, 'warn');
  assert.equal(read({ dir: 'data-2' }).by.disk, '40 % | de data-2');
});

test('pills: what lasts has an end, a lost broker reaches the end, the types filtered are shut', () => {
  const [a, b] = pillsOf([stop(H), setting], ['stop'], 24 * H, words);
  assert.deepEqual([a.to, a.tone, a.words, a.shut], [24 * H, 'bad', 'broker perdu', false]);
  assert.deepEqual([b.to, b.shut, b.short], [undefined, true, 'réglage']);
  assert.equal(changeSay({ id: 'm', kind: 'moved', from: 0, received: 40 }, words).words, '40 réplicas reçus');
});

test('a reading is old only when an older value is shown in its place', () => {
  const ok = { status: 'fulfilled', value: 1 } as PromiseSettledResult<unknown>;
  const ko = { status: 'rejected', reason: 'x' } as PromiseSettledResult<unknown>;
  // Never read since the opening: nothing old is on screen.
  assert.equal(readTimes({ changes: ok, isr: ko }, { changes: 1, isr: null }, { changes: 100 }, 200).stale, null);
  const first = readTimes({ changes: ok, isr: ko }, { changes: 1, isr: 2 }, { changes: 100, isr: 100 }, 200);
  assert.deepEqual(first, { times: { changes: 200, isr: 100 }, stale: 100 });
  assert.equal(readTimes({ changes: ok, isr: ok }, { changes: 1, isr: 2 }, first.times, 300).stale, null);
});
