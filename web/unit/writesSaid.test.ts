// The words of the axis Write, in French and in English: the verdict and the figures of the head, the line of a broker, the advice and its
// command: `npm run test:unit`. The answers of the route are examples of its contract.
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
const { prefs } = (await import(PREFS)) as { prefs: { lang: 'fr' | 'en' } };
const said = await import('../src/lib/writes/said.ts');
const { adviceCommand } = await import('../src/lib/writes/command.ts');
const { fr, en } = await import('../src/lib/i18n/writes.ts');
import type { WriteAdvice, WriteAdviceCode, WriteBroker, WriteState, Writes } from '../src/lib/api/writes.ts';

type Lang = 'fr' | 'en';
const CATALOGUES: Record<Lang, Record<string, string>> = { fr, en };
const words = (lang: Lang) => {
  prefs.lang = lang;
  const t = (key: string, vars: Record<string, string | number> = {}) => {
    prefs.lang = lang;
    return Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), CATALOGUES[lang][key] ?? `?${key}`);
  };
  return { t, tn: (key: string, n: number, vars: Record<string, string | number> = {}) => t(`${key}.${(lang === 'fr' ? n <= 1 : n === 1) ? 'one' : 'other'}`, { n, ...vars }) };
};
const LANGS: Lang[] = ['fr', 'en'];
const nb = (s: string) => s.replaceAll('\u00a0', ' ').replaceAll('\u202f', ' ');

const AT = Date.UTC(2026, 11, 28, 13, 5);
const SINCE = Date.UTC(2026, 11, 28, 10, 12);
const broker = (id: number, more: Partial<WriteBroker> = {}): WriteBroker => ({ id, state: 'ok', mean_ms: 1.3, usual_ms: 1.3, p99_ms: 6, ...more });
const eleven = (more: (id: number) => Partial<WriteBroker> = () => ({})) => Array.from({ length: 11 }, (_, i) => broker(i + 1, more(i + 1)));
const base: Writes = { at: AT, live: true, state: 'ok', mean_ms: 1.3, usual_ms: 1.3, lots: 1153, messages_per_lot: 4, bytes_per_lot: 2867, busiest: { broker: 3, pool: 'networks', busy: 0.03 }, brokers: eleven() };
const slow: Writes = {
  ...base,
  state: 'slow',
  mean_ms: 31,
  since: SINCE,
  cause: { broker: 5, step: 'copies', waiting: [1, 2, 3, 4, 9, 10, 11, 12] },
  brokers: eleven((id) => (id === 5 ? { state: 'slow', mean_ms: 26, steps: { leader: 25 } } : { state: 'slow', mean_ms: 32, waits_for: 5, step: 'copies' })),
};

test('a duration: under 1 ms it says so, then one decimal, then whole milliseconds', () => {
  for (const lang of LANGS) {
    prefs.lang = lang;
    const dot = lang === 'fr' ? ',' : '.';
    assert.deepEqual([0.4, 1.3, 9, 9.97, 40, 40.4, 120].map((v) => nb(said.duration(v)!)), ['< 1 ms', `1${dot}3 ms`, '9 ms', '10 ms', '40 ms', '40 ms', '120 ms']);
  }
  assert.equal(said.duration(undefined), null);
  assert.equal(said.duration(-1), null);
});

test('the axis is tagged with the mean time of a write, only when it is measured', () => {
  prefs.lang = 'fr';
  assert.equal(nb(said.axisTag(slow)!), '31 ms');
  assert.equal(said.axisTag({ ...base, state: 'unknown' }), null);
  assert.equal(said.axisTag({ ...base, state: 'silent' }), null);
  assert.equal(said.axisTag(null), null);
});

test('the head, a broker that makes the others wait: verdict, mean and habit, since when, threads, batches', () => {
  const top = (lang: Lang) => said.writeTop(slow, words(lang));
  const f = top('fr');
  assert.equal(f.verdict.niveau, 'warn');
  assert.equal(f.verdict.nom, 'Broker 5 fait attendre');
  assert.equal(f.verdict.texte, '8 brokers sur 11 l’attendent');
  assert.deepEqual(f.items.map((i) => [i.id, nb(i.valeur), nb(i.libelle)]), [
    ['write', '31 ms', 'par écriture, d’habitude 1,3 ms'],
    ['since', 'depuis 10:12', 'soit 2 h 53'],
    ['busy', '3 %', 'des threads occupés, au plus'],
    ['lots', '1 153 lots/s', '4,0 messages, 2,8 Kio par lot'],
  ]);
  const e = top('en');
  assert.equal(e.verdict.nom, 'Broker 5 makes the others wait');
  assert.equal(e.verdict.texte, '8 brokers of 11 wait for it');
  assert.deepEqual(e.items.map((i) => nb(i.valeur)), ['31 ms', 'since 10:12', '3 %', '1,153 batches/s']);
});

test('the head, no broker named: the step says it, one broker is said in the singular', () => {
  for (const [step, fr_, en_] of [['queue', 'Les écritures font la queue', 'Writes are queuing'], ['copies', 'Les copies sont lentes', 'Copies are slow'], ['response', 'Les réponses sortent mal', 'Responses are going out badly'], ['leader', 'Les écritures sont lentes chez le leader', 'Writes are slow at the leader']] as const) {
    const w = { ...slow, cause: { step } };
    assert.equal(said.writeTop(w, words('fr')).verdict.nom, fr_);
    assert.equal(said.writeTop(w, words('en')).verdict.nom, en_);
  }
  const none = said.writeTop({ ...slow, cause: undefined }, words('fr')).verdict;
  assert.equal(none.nom, 'Les écritures sont lentes');
  assert.equal(nb(none.texte), '31 ms par écriture, aucun broker ne se détache');
  assert.equal(said.writeTop({ ...slow, cause: { broker: 5, step: 'copies', waiting: [1] } }, words('fr')).verdict.texte, '1 broker sur 11 l’attend');
});

test('the head, a slow broker that nobody waits for: the verdict names what it does itself, never « fait attendre »', () => {
  const at = (step: 'queue' | 'leader' | 'response', own: Partial<WriteBroker>, others: Partial<WriteBroker> = {}): Writes => ({
    ...base,
    state: 'slow',
    mean_ms: 41,
    since: SINCE,
    cause: { broker: 3, step },
    brokers: eleven((id) => (id === 3 ? { state: 'slow', mean_ms: 41, step, ...own } : others)),
  });
  const say = (w: Writes, lang: Lang) => {
    const v = said.writeTop(w, words(lang)).verdict;
    return [v.nom, nb(v.texte)];
  };
  assert.deepEqual(say(at('queue', {}), 'fr'), ['Les écritures font la queue', 'broker 3, 41 ms par écriture']);
  assert.deepEqual(say(at('queue', { advice: { code: 'handlers', broker: 3 } }), 'fr'), ['Les écritures font la queue', 'broker 3, 41 ms par écriture']);
  assert.deepEqual(say(at('queue', { advice: { code: 'relieve', broker: 3 } }), 'fr'), ['Broker 3 n’en peut plus', 'broker 3, 41 ms par écriture']);
  assert.deepEqual(say(at('leader', {}), 'fr'), ['Broker 3 écrit lentement', 'broker 3, 41 ms par écriture']);
  assert.deepEqual(say(at('response', {}), 'fr'), ['Les réponses sortent mal', 'broker 3, 41 ms par écriture']);
  assert.deepEqual(say(at('leader', {}), 'en'), ['Broker 3 writes slowly', 'broker 3, 41 ms a write']);
  assert.deepEqual(say(at('queue', { advice: { code: 'relieve', broker: 3 } }), 'en'), ['Broker 3 cannot cope', 'broker 3, 41 ms a write']);
  // Several brokers slow at the same step: their number.
  const three = at('leader', {}, {});
  three.brokers = three.brokers!.map((b) => (b.id === 4 || b.id === 8 ? { ...b, state: 'slow', step: 'leader' } : b));
  assert.deepEqual(say(three, 'fr'), ['Broker 3 écrit lentement', '3 brokers, 41 ms par écriture']);
  assert.deepEqual(say(three, 'en'), ['Broker 3 writes slowly', '3 brokers, 41 ms a write']);
});

test('the head, nothing wrong: Kafka does not slow, with its habit and its 99 %', () => {
  const f = said.writeTop(base, words('fr'));
  assert.equal(f.verdict.niveau, 'ok');
  assert.equal(f.verdict.nom, 'Kafka ne freine pas');
  assert.equal(nb(f.verdict.texte), 'une écriture prend 1,3 ms');
  assert.deepEqual(f.items.map((i) => [i.id, nb(i.valeur), nb(i.libelle)]), [
    ['usual', 'comme d’habitude', '1,3 ms à cette heure'],
    ['p99', '6 ms', '99 % durent moins'],
    ['busy', '3 %', 'des threads occupés, au plus'],
    ['lots', '1 153 lots/s', '4,0 messages, 2,8 Kio par lot'],
  ]);
  const e = said.writeTop(base, words('en'));
  assert.equal(e.verdict.nom, 'Kafka is not slowing anything');
  assert.equal(nb(e.items[0].libelle), '1.3 ms at this hour');
});

test('the head, a figure that is not known is left out, never 0', () => {
  const w = { ...base, usual_ms: undefined, busiest: undefined, lots: undefined, brokers: eleven(() => ({ p99_ms: undefined })) };
  // Without habit, « sous 20 ms » says what is known; nothing else is made up.
  assert.deepEqual(said.writeTop(w, words('fr')).items.map((i) => [i.id, nb(i.valeur), i.libelle]), [['usual', 'sous 20 ms', '']]);
  assert.deepEqual(said.writeTop({ ...w, limit_ms: 30 }, words('en')).items.map((i) => nb(i.valeur)), ['under 30 ms']);
  const slowNoSince = said.writeTop({ ...slow, since: undefined, busiest: { broker: 1, pool: 'handlers', busy: 0 } }, words('fr'));
  assert.deepEqual(slowNoSince.items.map((i) => [i.id, nb(i.valeur)]), [['write', '31 ms'], ['busy', '0 %'], ['lots', '1 153 lots/s']]);
});

test('the head, one state each: high, quiet, unknown, silent, empty', () => {
  const state = (s: WriteState, more: Partial<Writes> = {}) => ({ ...base, state: s, ...more });
  const cases: [WriteState, Partial<Writes>, string, string, string][] = [
    ['high', { mean_ms: 40, usual_ms: 40 }, 'note', 'Écritures longues', '40 ms, comme d’habitude'],
    ['high', { mean_ms: 40, usual_ms: undefined }, 'note', 'Écritures longues', '40 ms, habitude pas encore connue'],
    ['high', { mean_ms: 40, usual_ms: 1.3 }, 'note', 'Écritures longues', '40 ms, d’habitude 1,3 ms'],
    ['quiet', {}, 'note', 'Peu d’écritures', 'moins d’une par seconde : rien à juger'],
    ['unknown', {}, 'mute', 'Écriture non mesurée', 'aucun agent ne remonte la durée des écritures'],
    ['silent', {}, 'mute', 'Agents muets', 'la durée des écritures n’est plus mesurée'],
    ['empty', {}, 'note', 'Rien à écrire', 'aucune partition'],
  ];
  for (const [s, more, niveau, nom, texte] of cases) {
    const v = said.writeTop(state(s, more), words('fr')).verdict;
    assert.deepEqual([v.niveau, v.nom, nb(v.texte)], [niveau, nom, nb(texte)], s);
    const e = said.writeTop(state(s, more), words('en')).verdict;
    assert.ok(!e.nom.includes('?wr.') && !e.texte.includes('?wr.'), `${s} has its English words`);
  }
  // Nothing measured says no figure.
  for (const s of ['unknown', 'silent', 'empty'] as const) assert.deepEqual(said.writeTop(state(s), words('fr')).items, []);
});

test('the habit: one phrase for the head and the line of a broker', () => {
  const habit = (mean: number | undefined, usual: number | undefined, state: WriteState, lang: Lang = 'fr', limit?: number) => nb(said.habitSaid(mean, usual, state, limit, words(lang)));
  assert.equal(habit(1.3, 1.3, 'ok'), 'comme d’habitude');
  assert.equal(habit(1.69, 1.3, 'ok'), 'comme d’habitude', 'at most 1.3 times');
  assert.equal(habit(1.7, 1.3, 'ok'), 'comme d’habitude', 'within 1 ms');
  assert.equal(habit(2.4, 1.3, 'ok'), 'd’habitude 1,3 ms');
  assert.equal(habit(2.4, 1.3, 'ok', 'en'), 'usually 1.3 ms');
  assert.equal(habit(52, 40, 'high'), 'comme d’habitude');
  assert.equal(habit(53, 40, 'high'), 'd’habitude 40 ms');
  assert.equal(habit(5, undefined, 'ok'), 'sous 20 ms');
  assert.equal(habit(5, undefined, 'ok', 'en', 30), 'under 30 ms');
  assert.equal(habit(40, undefined, 'high'), 'habitude pas encore connue');
  assert.equal(habit(40, undefined, 'high', 'en'), 'usual time not known yet');
});

test('the line of a broker, one per state', () => {
  const line = (b: WriteBroker, w: Writes = slow, lang: Lang = 'fr') => {
    const l = said.brokerLine(b, w, words(lang));
    return { ...l, text: nb(l.text) };
  };
  const by = (id: number) => slow.brokers!.find((b) => b.id === id)!;
  assert.deepEqual(line(by(1)), { text: 'attend broker 5', warn: true });
  assert.deepEqual(line(by(5)), { text: '8 brokers l’attendent', warn: true });
  assert.deepEqual(line(by(5), slow, 'en'), { text: '8 brokers wait for it', warn: true });
  assert.deepEqual(line(by(1), slow, 'en'), { text: 'waits for broker 5', warn: true });
  assert.equal(line({ ...by(5) }, { ...slow, cause: { broker: 5, waiting: [1] } }).text, '1 broker l’attend');
  // Named for its late copies, and fast itself, or written nothing: the others wait for it all the same.
  const late = { ...slow, cause: { broker: 3, step: 'copies' as const, waiting: [1, 2] } };
  assert.deepEqual(line(broker(3, { state: 'ok' }), late), { text: '2 brokers l’attendent', warn: true });
  assert.deepEqual(line(broker(3, { state: 'quiet', lots: 0 }), late), { text: '2 brokers l’attendent', warn: true });
  assert.equal(line(broker(7, { state: 'slow', step: 'queue' })).text, 'lent : file d’attente');
  assert.equal(line(broker(7, { state: 'slow' })).text, 'lente');
  assert.deepEqual(line(broker(6), base), { text: 'comme d’habitude', warn: false });
  assert.deepEqual(line(broker(2, { waits_for: 5, mean_ms: 9 }), slow), { text: 'attend broker 5', warn: false });
  assert.deepEqual(line(broker(2, { waits_for: 5 }), slow, 'en'), { text: 'waits for broker 5', warn: false });
  assert.equal(nb(line(broker(6, { state: 'high', mean_ms: 40, usual_ms: 40 }), base).text), '40 ms, comme d’habitude');
  assert.equal(nb(line(broker(6, { state: 'high', mean_ms: 40, usual_ms: 40 }), base, 'en').text), '40 ms, as usual');
  assert.equal(nb(line(broker(6, { state: 'high', mean_ms: 40 }), base).text), '40 ms, d’habitude 1,3 ms');
  assert.equal(nb(line(broker(6, { state: 'high', mean_ms: 40, usual_ms: undefined }), base).text), '40 ms, habitude pas encore connue');
  assert.equal(nb(line(broker(6, { state: 'high', mean_ms: 40, usual_ms: undefined }), base, 'en').text), '40 ms, usual time not known yet');
  assert.equal(nb(line(broker(6, { usual_ms: undefined }), base).text), 'sous 20 ms');
  assert.equal(nb(line(broker(6, { usual_ms: undefined }), { ...base, limit_ms: 30 }, 'en').text), 'under 30 ms');
  assert.equal(line(broker(6, { state: 'quiet' }), base).text, 'peu d’écritures');
  assert.equal(line(broker(6, { state: 'unknown' }), base).text, 'non mesuré');
  assert.equal(line(broker(6, { state: 'silent' }), base).text, 'ne se mesure plus');
  assert.equal(line(broker(7, { state: 'empty' }), base).text, 'aucune partition');
  for (const s of ['ok', 'quiet', 'unknown', 'silent', 'empty'] as const) assert.ok(!line(broker(6, { state: s }), base, 'en').text.includes('?wr.'), s);
});

test('the advice, one sentence per code, in both languages', () => {
  const brokers = [broker(5, { steps: { leader: 25 }, mean_ms: 1.3, throttle_ms: 240 }), broker(6, { steps: { leader: 0.4 } }), broker(7, { steps: { leader: 0.8 } }), broker(3, { acks_all: false, cpu: 1 }), broker(2, { acks_all: true })];
  const cases: [WriteAdvice, string, string][] = [
    [{ code: 'follower', broker: 5, times: 2, leader_ms: 25, others_ms: 0.6 }, 'Regarder d’abord le disque de broker 5 : il met 25 ms à écrire chez lui, les autres moins de 1 ms. En attendant, lui retirer des copies : il en porte deux fois plus que les autres.', 'Look at the disk of broker 5 first: it takes 25 ms to write locally, the others under 1 ms. Meanwhile, take copies off it: it carries two times more than the others.'],
    [{ code: 'follower', broker: 5, times: 2.4, leader_ms: 25, others_ms: 0.6 }, 'Regarder d’abord le disque de broker 5 : il met 25 ms à écrire chez lui, les autres moins de 1 ms. En attendant, lui retirer des copies : il en porte 2,4 fois plus que les autres.', 'Look at the disk of broker 5 first: it takes 25 ms to write locally, the others under 1 ms. Meanwhile, take copies off it: it carries 2.4 times more than the others.'],
    [{ code: 'follower', broker: 5, value: 8, leader_ms: 25, others_ms: 0.6 }, 'Regarder d’abord le disque de broker 5 : il met 25 ms à écrire chez lui, les autres moins de 1 ms. En attendant, lui retirer des copies.', 'Look at the disk of broker 5 first: it takes 25 ms to write locally, the others under 1 ms. Meanwhile, take copies off it.'],
    [{ code: 'follower', broker: 5, leader_ms: 25, others_ms: 0.6 }, 'Regarder d’abord le disque de broker 5 : il met 25 ms à écrire chez lui, les autres moins de 1 ms. En attendant, lui retirer des copies.', 'Look at the disk of broker 5 first: it takes 25 ms to write locally, the others under 1 ms. Meanwhile, take copies off it.'],
    [{ code: 'follower', broker: 9 }, 'Regarder broker 9 : c’est le seul suiveur que les brokers qui attendent ont en commun.', 'Look at broker 9: it is the only follower that the brokers that wait have in common.'],
    [{ code: 'fetchers', key: 'num.replica.fetchers', value: 2 }, 'Aucun suiveur ne se détache. Donner à chaque broker un deuxième thread de copie, puis mesurer ; quatre au plus. Si un broker attend bien plus que les autres, voir sa carte réseau.', 'No follower stands out. Give every broker a second copy thread, then measure; four at most. If a broker waits far longer than the others, look at its network card.'],
    [{ code: 'fetchers', key: 'num.replica.fetchers', value: 4 }, 'Aucun suiveur ne se détache. Passer à quatre threads de copie par broker, puis mesurer ; au-delà, regarder le réseau entre les racks. Si un broker attend bien plus que les autres, voir sa carte réseau.', 'No follower stands out. Go to four copy threads per broker, then measure; beyond that, look at the network between the racks. If a broker waits far longer than the others, look at its network card.'],
    [{ code: 'network_racks' }, 'Même avec quatre threads de copie, les copies restent lentes. Regarder le réseau entre les racks, puis leurs disques.', 'Even with four copy threads, copies stay slow. Look at the network between the racks, then at their disks.'],
    [{ code: 'handlers', broker: 3, key: 'num.io.threads', value: 16 }, 'Le processeur est libre : ajouter des threads aide. Doubler au plus, puis mesurer.', 'The processor is free: adding threads helps. Double them at most, then measure.'],
    [{ code: 'relieve', broker: 3, times: 3 }, 'Alléger broker 3 : son processeur est occupé à 100 %.', 'Lighten broker 3: its processor is 100 % busy.'],
    [{ code: 'fetchers', key: 'num.replica.fetchers' }, 'Aucun suiveur ne se détache. Donner à chaque broker plus de threads de copie (num.replica.fetchers : 2, puis 4), puis mesurer. Si un broker attend bien plus que les autres, voir sa carte réseau.', 'No follower stands out. Give every broker more copy threads (num.replica.fetchers: 2, then 4), then measure. If a broker waits far longer than the others, look at its network card.'],
    [{ code: 'relieve', broker: 2 }, 'Alléger broker 2 : son processeur est plein.', 'Lighten broker 2: its processor is full.'],
    [{ code: 'check_cpu', broker: 3 }, 'Regarder d’abord le processeur et les pauses (GC) de broker 3.', 'Look at the processor and the pauses (GC) of broker 3 first.'],
    [{ code: 'check_gc', broker: 3 }, 'Processeur libre. Regarder ses pauses (GC).', 'Processor free. Look at its pauses (GC).'],
    [{ code: 'leader_disk', broker: 3 }, 'Regarder son disque, et les brokers de la même machine. Il n’attend personne : ses producteurs sont en acks=1 ou 0.', 'Look at its disk, and at the brokers of the same machine. It waits for nobody: its producers use acks=1 or 0.'],
    [{ code: 'leader_disk', broker: 2 }, 'Regarder son disque, et les brokers de la même machine.', 'Look at its disk, and at the brokers of the same machine.'],
    [{ code: 'leader_disk', broker: 9 }, 'Regarder son disque, et les brokers de la même machine.', 'Look at its disk, and at the brokers of the same machine.'],
    [{ code: 'networks', broker: 3, key: 'num.network.threads', value: 6 }, 'Les threads réseau sont presque tous occupés. En ajouter, doubler au plus.', 'Almost all the network threads are busy. Add some, double them at most.'],
    [{ code: 'quota', broker: 5 }, 'Kafka répond en 1,3 ms, puis impose 240 ms d’attente au producteur qui dépasse son quota. Relever la limite, ou lisser l’envoi.', 'Kafka answers in 1.3 ms, then makes the producer that exceeds its quota wait 240 ms. Raise the limit, or smooth the sending.'],
    [{ code: 'quota', broker: 6 }, 'Un quota fait patienter les producteurs. Relever la limite, ou lisser l’envoi.', 'A quota makes the producers wait. Raise the limit, or smooth the sending.'],
  ];
  const codes = new Set<WriteAdviceCode>(cases.map(([a]) => a.code));
  assert.equal(codes.size, 10, 'every code has a case');
  // The comparison is the server's, never worked out again here: 3 ms elsewhere, 25 ms here.
  const slower = [broker(5, { steps: { leader: 25 } }), broker(6, { steps: { leader: 1 } })];
  const stands = { leader_ms: 25, others_ms: 3 };
  assert.equal(nb(said.adviceSaid({ code: 'follower', broker: 5, ...stands }, words('fr'), slower)), 'Regarder d’abord le disque de broker 5 : il met 25 ms à écrire chez lui, les autres 3 ms. En attendant, lui retirer des copies.');
  assert.equal(nb(said.adviceSaid({ code: 'follower', broker: 5, ...stands }, words('en'), slower)), 'Look at the disk of broker 5 first: it takes 25 ms to write locally, the others 3 ms. Meanwhile, take copies off it.');
  assert.equal(nb(said.adviceSaid({ code: 'follower', broker: 5, times: 2, ...stands }, words('fr'), slower, { short: true })), 'Regarder d’abord le disque de broker 5 : il met 25 ms à écrire chez lui, les autres 3 ms.');
  // The server gives no time as a leader: it does not stand out. No figure, the copy they have in common; under 5 ms, its disk answers fast.
  const level = (leader: number, others: number) => [broker(5, { steps: { leader } }), broker(6, { steps: { leader: others }, waits_for: 5 }), broker(7, { steps: { leader: others }, waits_for: 5 })];
  const common = 'Regarder broker 5 : c’est le seul suiveur que les 2 brokers qui attendent ont en commun. Son disque répond vite : voir son réseau et ses pauses (GC).';
  assert.equal(nb(said.adviceSaid({ code: 'follower', broker: 5 }, words('fr'), level(4, 0.5))), common, 'under 5 ms');
  assert.equal(nb(said.adviceSaid({ code: 'follower', broker: 5 }, words('fr'), level(12, 6))), common.replace(/ Son disque.*$/, ''), 'under 3 times the others: 12 ms is not said fast');
  assert.equal(nb(said.adviceSaid({ code: 'follower', broker: 5 }, words('en'), level(4, 0.5))), 'Look at broker 5: it is the only follower that the 2 brokers that wait have in common. Its disk answers fast: look at its network and its pauses (GC).');
  // Without a measure of its disk, no last sentence.
  assert.equal(nb(said.adviceSaid({ code: 'follower', broker: 5 }, words('fr'), [broker(6, { waits_for: 5 }), broker(7, { waits_for: 5 })])), 'Regarder broker 5 : c’est le seul suiveur que les 2 brokers qui attendent ont en commun.');
  // The machine is full, not the process: more threads would not help.
  const machine = [broker(3, { cpu: 0.25, machine_cpu: 0.95 })];
  assert.equal(nb(said.adviceSaid({ code: 'relieve', broker: 3, machine: true }, words('fr'), machine)), nb('Alléger la machine de broker 3 : son processeur est occupé à 95 %. Des threads de plus n’aideraient pas.'));
  assert.equal(nb(said.adviceSaid({ code: 'relieve', broker: 3, machine: true }, words('en'), machine)), nb('Lighten the machine of broker 3: its processor is 95 % busy. More threads would not help.'));
  // The processor read is the machine's for want of a measure of the process: no machine_cpu, the cpu stands in for it.
  const ofMachine = [broker(3, { cpu: 0.9 })];
  assert.equal(nb(said.adviceSaid({ code: 'relieve', broker: 3, machine: true }, words('fr'), ofMachine)), nb('Alléger la machine de broker 3 : son processeur est occupé à 90 %. Des threads de plus n’aideraient pas.'));
  assert.equal(nb(said.adviceSaid({ code: 'relieve', broker: 3, machine: true }, words('en'), ofMachine)), nb('Lighten the machine of broker 3: its processor is 90 % busy. More threads would not help.'));
  assert.equal(nb(said.adviceSaid({ code: 'relieve', broker: 3, machine: true }, words('fr'), [broker(3)])), nb('Alléger broker 3 : son processeur est plein.'));
  // Free threads, and yet the queue: said first.
  const free = [broker(3, { step: 'queue', handlers_busy: 0.1 }), broker(4, { step: 'response', network_busy: 0.9 })];
  assert.equal(nb(said.adviceSaid({ code: 'check_cpu', broker: 3 }, words('fr'), free)), 'Ses threads sont libres, et pourtant les requêtes attendent. Regarder d’abord le processeur et les pauses (GC) de broker 3.');
  assert.equal(nb(said.adviceSaid({ code: 'check_cpu', broker: 4 }, words('fr'), free)), 'Regarder d’abord le processeur et les pauses (GC) de broker 4.');
  // The processor of the broker is read and low: the machine first, then the pauses; never the network card, which a real one saturated does not show at the response. The threads
  // busy on a shared machine: the machine, then the threads. One broker alone on its page says « ses »; several, « Broker 3 : ».
  const at = (step: 'queue' | 'response', busy?: number) => [broker(3, { step, cpu: 0.2, handlers_busy: step === 'queue' ? busy : 0.03, network_busy: step === 'response' ? busy : 0.02 })];
  const say = (a: WriteAdvice, bs: WriteBroker[], lang: 'fr' | 'en', named = false) => nb(said.adviceSaid(a, words(lang), bs, { named }));
  const m = { code: 'check_cpu', broker: 3, machine: true } as const;
  const busy = { ...m, key: 'num.network.threads' } as const;
  assert.equal(say(busy, at('response', 0.9), 'fr'), nb('Ses threads sont presque tous occupés, et d’autres brokers partagent sa machine. Regarder d’abord le processeur de la machine, que Koncierge ne mesure pas. S’il est libre, ajouter des threads (num.network.threads).'));
  assert.equal(say(busy, at('response', 0.9), 'en'), nb('Its threads are almost all busy, and other brokers share its machine. Look first at the processor of the machine, which Koncierge does not measure. If it is free, add threads (num.network.threads).'));
  assert.equal(say(m, at('response', 0.1), 'fr'), nb('Threads libres, processeur à 20 %. Regarder d’abord celui de sa machine, que Koncierge ne mesure pas, puis ses pauses (GC).'));
  assert.equal(say(m, at('response', 0.1), 'en'), nb('Threads free, processor at 20 %. Look first at the one of its machine, which Koncierge does not measure, then at its pauses (GC).'));
  assert.equal(say(m, at('queue', 0.1), 'fr'), nb('Threads libres, processeur à 20 %. Regarder d’abord celui de sa machine, que Koncierge ne mesure pas, puis ses pauses (GC).'));
  assert.equal(say(m, at('queue', 0.1), 'en'), nb('Threads free, processor at 20 %. Look first at the one of its machine, which Koncierge does not measure, then at its pauses (GC).'));
  assert.equal(say(m, at('response'), 'fr'), nb('Processeur à 20 %. Regarder d’abord celui de sa machine, que Koncierge ne mesure pas, puis ses pauses (GC).'));
  assert.equal(say(m, at('queue'), 'en'), nb('Processor at 20 %. Look first at the one of its machine, which Koncierge does not measure, then at its pauses (GC).'));
  const gc = { code: 'check_gc', broker: 3 } as const;
  assert.equal(say(gc, at('response', 0.1), 'fr'), nb('Threads et processeur libres. Regarder ses pauses (GC).'));
  assert.equal(say(gc, at('response', 0.1), 'en'), nb('Threads and processor free. Look at its pauses (GC).'));
  assert.equal(say(gc, at('queue', 0.1), 'fr'), nb('Threads et processeur libres. Regarder ses pauses (GC).'));
  assert.equal(say(gc, at('queue', 0.1), 'en'), nb('Threads and processor free. Look at its pauses (GC).'));
  assert.equal(say(gc, at('response'), 'fr'), nb('Processeur libre. Regarder ses pauses (GC).'));
  assert.equal(say(gc, at('queue'), 'en'), nb('Processor free. Look at its pauses (GC).'));
  assert.equal(say(m, at('response', 0.1), 'fr', true), nb('Broker 3 : threads libres, processeur à 20 %. Regarder d’abord celui de sa machine, que Koncierge ne mesure pas, puis ses pauses (GC).'));
  assert.equal(say(gc, at('queue'), 'en', true), nb('Broker 3: processor free. Look at its pauses (GC).'));
  assert.equal(say(busy, at('response', 0.9), 'fr', true), nb('Broker 3 : ses threads sont presque tous occupés, et d’autres brokers partagent sa machine. Regarder d’abord le processeur de la machine, que Koncierge ne mesure pas. S’il est libre, ajouter des threads (num.network.threads).'));
  // Without the processor of the broker, the same sentence at the response.
  assert.equal(say({ code: 'check_cpu', broker: 3 }, at('response', 0.9), 'fr'), nb('Regarder d’abord le processeur et les pauses (GC) de broker 3.'));
  assert.equal(say({ code: 'check_cpu', broker: 3 }, at('response', 0.9), 'en'), nb('Look at the processor and the pauses (GC) of broker 3 first.'));
  for (const [advice, f, e] of cases) {
    assert.equal(nb(said.adviceSaid(advice, words('fr'), brokers)), nb(f), `fr ${advice.code}`);
    assert.equal(nb(said.adviceSaid(advice, words('en'), brokers)), nb(e), `en ${advice.code}`);
  }
});

test('every key of French has its English, and the other way', () => {
  assert.deepEqual(Object.keys(en).sort(), Object.keys(fr).sort());
});

test('the command of an advice: per broker, or for all with --entity-default; none when no setting changes', () => {
  assert.equal(
    adviceCommand({ code: 'handlers', broker: 3, key: 'num.io.threads', value: 16 }),
    'kafka-configs.sh --bootstrap-server … \\\n  --command-config admin.properties \\\n  --entity-type brokers --entity-name 3 --alter \\\n  --add-config num.io.threads=16',
  );
  assert.equal(
    adviceCommand({ code: 'networks', broker: 3, key: 'num.network.threads', value: 6 }),
    'kafka-configs.sh --bootstrap-server … \\\n  --command-config admin.properties \\\n  --entity-type brokers --entity-name 3 --alter \\\n  --add-config num.network.threads=6',
  );
  for (const value of [2, 4]) {
    assert.equal(
      adviceCommand({ code: 'fetchers', key: 'num.replica.fetchers', value }),
      `kafka-configs.sh --bootstrap-server … \\\n  --command-config admin.properties \\\n  --entity-type brokers --entity-default --alter \\\n  --add-config num.replica.fetchers=${value}`,
    );
  }
  // The key of the code stands when the server does not say it.
  assert.match(adviceCommand({ code: 'fetchers', value: 2 })!, /num\.replica\.fetchers=2$/);
  for (const code of ['follower', 'network_racks', 'relieve', 'check_cpu', 'check_gc', 'leader_disk', 'quota'] as const) assert.equal(adviceCommand({ code, broker: 3, key: 'num.io.threads', value: 16 }), null, code);
  assert.equal(adviceCommand({ code: 'check_cpu', broker: 3, key: 'num.network.threads', machine: true }), null, 'the machine is looked at before any setting: no command, key included');
  assert.equal(adviceCommand({ code: 'handlers', key: 'num.io.threads', value: 16 }), null, 'a broker setting needs its broker');
  assert.equal(adviceCommand({ code: 'handlers', broker: 3, key: 'num.io.threads' }), null, 'and its value');
  assert.equal(adviceCommand({ code: 'handlers', broker: 3, key: 'x; rm -rf /', value: 1 }), null, 'a setting is never anything else than a name');
});

test('« Que faire ? »: the advice of the cause, else the calm, accorded to the habit', () => {
  const todo = (w: Writes, lang: Lang = 'fr', ids?: number[]) => {
    const r = said.writeTodo(w, words(lang), ids);
    return r && { ...r, text: nb(r.text) };
  };
  assert.equal(nb(todo(base)!.text), 'Rien côté Kafka : une écriture prend 1,3 ms, comme d’habitude. Si un producteur ralentit, regarder chez lui : ses lots, ses filtres, son réseau.');
  assert.equal(nb(todo(base, 'en')!.text), 'Nothing on the Kafka side: a write takes 1.3 ms, as usual. If a producer slows down, look at it: its batches, its filters, its network.');
  assert.match(todo({ ...base, mean_ms: 3 })!.text, /prend 3 ms, d’habitude 1,3 ms\./);
  assert.match(todo({ ...base, usual_ms: undefined, brokers: eleven(() => ({ usual_ms: undefined })) })!.text, /prend 1,3 ms, sous 20 ms\./);
  assert.equal(todo({ ...base, state: 'quiet' }), null);
  const w: Writes = { ...slow, brokers: slow.brokers!.map((b) => (b.id === 5 ? { ...b, steps: { leader: 25 }, advice: { code: 'follower', broker: 5, leader_ms: 25, others_ms: 0.4 } } : b.id === 1 ? { ...b, steps: { leader: 0.4 } } : b)) };
  const r = todo(w)!;
  assert.deepEqual([r.broker, r.advice?.code, r.calm], [5, 'follower', undefined]);
  assert.match(r.text, /^Regarder d’abord le disque de broker 5 : il met 25 ms/);
  assert.deepEqual(said.brokerNames(5), ['broker 5', 'Broker 5']);
});

test('a rack or a machine: the head speaks of its brokers only, the broker in cause stays named', () => {
  const top = (ids: number[], lang: Lang = 'fr') => said.writeTop({ ...slow, brokers: slow.brokers!.map((b) => ({ ...b, lots: b.id === 1 ? 300 : 100, mean_ms: b.id === 1 ? 40 : 20, p99_ms: b.id === 2 ? 70 : 6 })) }, words(lang), ids);
  const a = top([1, 2, 3, 6]);
  assert.equal(a.verdict.nom, 'Broker 5 fait attendre');
  assert.equal(a.verdict.texte, '3 de ses 4 brokers l’attendent');
  assert.equal(top([1, 2, 3, 6], 'en').verdict.texte, '3 of its 4 brokers wait for it');
  // (300 x 40 + 100 x 20 + 100 x 20 + 100 x 20) / 600 = 30: weighted by the batches.
  assert.deepEqual(a.items.slice(0, 1).map((i) => nb(i.valeur)), ['30 ms']);
  assert.equal(top([5, 6]).verdict.texte, 'aucun de ces brokers ne l’attend');
  const calm = said.writeTop({ ...slow, brokers: slow.brokers!.map((b) => (b.id === 6 || b.id === 7 ? { ...b, state: 'ok' as const, waits_for: undefined } : b)) }, words('fr'), [6, 7]);
  assert.equal(calm.verdict.nom, 'Kafka ne freine pas');
});

const { CASES, writesCase } = await import('../e2e/writes-cases.ts');

test('every case of the server: no phrase says « undefined », a bare key or a figure that is not there, in French and in English', () => {
  const bad = (s: string) => /undefined|NaN|\?wr\.|\bwr\.[a-z]|\?/.test(s);
  for (const kind of CASES) {
    const w = writesCase(kind, AT);
    for (const lang of LANGS) {
      const top = said.writeTop(w, words(lang));
      const said_: string[] = [top.verdict.nom, top.verdict.texte, ...top.items.flatMap((i) => [i.valeur, i.libelle])];
      for (const b of w.brokers ?? []) said_.push(said.brokerLine(b, w, words(lang)).text);
      const todo = said.writeTodo(w, words(lang));
      if (todo) said_.push(todo.text);
      const rack = said.writeTop(w, words(lang), [1, 2, 3, 4]);
      said_.push(rack.verdict.nom, rack.verdict.texte);
      for (const s of said_) assert.ok(!bad(s), `${kind} ${lang}: « ${s} »`);
    }
  }
});

test('the cases: a few brokers over the limit are named with their time, not the mean of the cluster', () => {
  const w = writesCase('high', AT);
  const some: Writes = { ...w, mean_ms: 4, brokers: w.brokers!.map((b) => (b.id === 3 ? { ...b, mean_ms: 34 } : { ...b, state: 'ok' as const, mean_ms: 3, usual_ms: 3 })) };
  assert.deepEqual([said.writeTop(some, words('fr')).verdict.nom, nb(said.writeTop(some, words('fr')).verdict.texte)], ['Écritures longues', 'broker 3, 34 ms par écriture']);
  const three: Writes = { ...some, brokers: some.brokers!.map((b) => (b.id === 4 || b.id === 5 ? { ...b, state: 'high' as const, mean_ms: 22 } : b)) };
  assert.equal(nb(said.writeTop(three, words('fr')).verdict.texte), '3 brokers, 34 ms au plus');
  assert.equal(nb(said.writeTop(three, words('en')).verdict.texte), '3 brokers, 34 ms at most');
  // All the brokers are long: the mean tells it.
  assert.match(nb(said.writeTop(w, words('fr')).verdict.texte), /^\d+ ms, comme d’habitude$/);
});

test('the cases: the advice of the copies is the follower, named by the brokers that wait', () => {
  const t = said.writeTodo(writesCase('slow', AT), words('fr'))!;
  assert.deepEqual([t.advice?.code, t.broker], ['follower', 5]);
  assert.match(nb(t.text), /^Regarder d’abord le disque de broker 5 : il met 25 ms à écrire chez lui, les autres moins de 1 ms\./);
  assert.equal(said.writeTodo(writesCase('calm', AT), words('fr'))!.calm, true);
});

test('the calm leads to the topics by batches when the caller gives the address, and says nothing otherwise', async () => {
  const { writeEtat } = await import('../src/pages/place/map/writeSide.ts');
  const etat = writeEtat(writesCase('calm', AT), words('fr'), undefined, () => undefined, undefined as never, { batches: '/c/k/org?tab=topics&by=batches' })!;
  assert.deepEqual(etat.conseils, []);
  assert.ok(etat.rien);
  assert.deepEqual([etat.calme?.href, etat.calme?.voir?.more, etat.calme?.testid], ['/c/k/org?tab=topics&by=batches', 'par lots', 'write-batches']);
  // The column shows either the calm alone or its way: the sentence is in both.
  assert.ok(etat.rien && etat.calme?.texte === etat.rien);
  assert.equal(writeEtat(writesCase('calm', AT), words('fr'), undefined, () => undefined, undefined as never)!.calme, undefined);
});

test('the lines of the broker chosen: the figures that are known, amber where the maquette is, none for a mute or an empty broker', () => {
  const rows = (w: Writes, ids: number[], lang: Lang = 'fr') => said.writeRows(w, ids, words(lang)).map((r) => [r.label, nb(r.value), r.tone ?? '']);
  const slowCase = writesCase('slow', AT);
  assert.deepEqual(rows(slowCase, [5]), [
    ['Une écriture', '26 ms', 'warn'], ['D’habitude', '1,3 ms', ''], ['dont leader', '25 ms', 'warn'], ['99 % sous', '58 ms', ''], ['Lots écrits', '48/s', ''], ['Partitions lues', '72/s', ''],
  ]);
  assert.deepEqual(rows(slowCase, [5], 'en').map((r) => r[0]), ['A write', 'Usually', 'of which leader'.replace('of which leader', 'of which leader'), '99% under', 'Batches written', 'Partitions read']);
  // A slow broker shows its longest step; one that is fine says nothing of the lag.
  assert.deepEqual(rows(writesCase('queue', AT), [3]).slice(0, 3).map((r) => r[0]), ['Une écriture', 'D’habitude', 'dont file d’attente']);
  assert.equal(rows(writesCase('queue', AT), [3])[2][2], 'warn');
  assert.deepEqual(rows(writesCase('queue', AT), [3, 4], 'en').map((r) => r[0]).slice(2, 3), ['of which queue']);
  // Mute or empty: no line, never 0.
  const silent = writesCase('silent', AT);
  assert.deepEqual(rows(silent, [3]), []);
  assert.deepEqual(rows(silent, [7]), []);
  assert.deepEqual(rows(writesCase('none', AT), [3]), []);
  // A rack: the mean of its brokers.
  const rack = rows({ ...slowCase, brokers: slowCase.brokers!.map((b) => (b.id === 1 ? { ...b, mean_ms: 10 } : b.id === 2 ? { ...b, mean_ms: 20 } : b)) }, [1, 2]);
  assert.equal(rack[0][1], '15 ms');
  for (const kind of CASES) for (const lang of LANGS) for (const r of said.writeRows(writesCase(kind, AT), [1, 2, 3, 4], words(lang))) assert.ok(!/undefined|NaN|\?/.test(r.label + r.value), `${kind} ${lang} ${r.label}`);
});

test('two racks, brokers 2 and 9 slow at the queue: the page of the rack of 9 speaks of 9, and of its advice', () => {
  const two: Writes = {
    ...base,
    state: 'slow',
    mean_ms: 20,
    since: SINCE,
    cause: { broker: 2, step: 'queue', waiting: [2] },
    brokers: eleven((id) =>
      id === 2 ? { state: 'slow', mean_ms: 40, step: 'queue', since: SINCE, advice: { code: 'handlers', broker: 2, key: 'num.io.threads', value: 16 } }
        : id === 9 ? { state: 'slow', mean_ms: 30, step: 'queue', since: SINCE + 60_000, advice: { code: 'handlers', broker: 9, key: 'num.io.threads', value: 16 } }
        : {}),
  };
  for (const lang of LANGS) {
    const rack = said.writeTop(two, words(lang), [9, 10, 11]);
    assert.equal(rack.verdict.niveau, 'warn');
    assert.match(nb(rack.verdict.texte), /broker 9, 30 ms/);
    assert.ok(!/broker 2/.test(rack.verdict.texte));
    assert.equal(nb(said.writeTop(two, words(lang), [1, 2, 3]).verdict.texte).includes('broker 2, 40 ms'), true);
  }
  // The date of a cause of the rack is the oldest of its slow brokers; the rack that has none does not say « Kafka ne freine pas » either way.
  assert.equal(said.writeTop(two, words('fr'), [9, 10, 11]).items.find((i) => i.id === 'since')?.valeur, 'depuis 10:13');
  assert.equal(said.writeTop(two, words('fr'), [6, 7, 8]).verdict.nom, 'Kafka ne freine pas');
  const todo = said.writeTodo(two, words('fr'), [9, 10, 11])!;
  assert.deepEqual([todo.broker, todo.advice?.code], [9, 'handlers']);
  assert.match(nb(todo.text), /^Broker 9 : le processeur est libre/);
  assert.equal(said.writeTodo(two, words('en'), [9, 10, 11])!.text.startsWith('Broker 9: the processor is free'), true);
  // The advice of a broker elsewhere is not given to a rack that has nothing to do with it.
  assert.equal(said.writeTodo({ ...two, brokers: two.brokers!.map((b) => (b.id === 9 ? { ...b, advice: undefined } : b)) }, words('fr'), [9, 10, 11]), null);
});

test('a rack whose broker waits for a broker of another rack: the cause and the advice are those of the cluster, named', () => {
  const w: Writes = { ...slow, brokers: slow.brokers!.map((b) => (b.id === 5 ? { ...b, advice: { code: 'leader_disk', broker: 5 } } : b)) };
  const t = said.writeTodo(w, words('fr'), [1, 2])!;
  assert.deepEqual([t.broker, t.advice?.code], [5, 'leader_disk']);
  assert.equal(nb(t.text), 'Broker 5 : regarder son disque, et les brokers de la même machine.');
  const calm = { ...w, brokers: w.brokers!.map((b) => (b.id >= 6 && b.id <= 8 ? { ...b, state: 'ok' as const, waits_for: undefined } : b)) };
  assert.equal(said.writeTodo(calm, words('fr'), [6, 7, 8]), null, 'a rack that does not wait for broker 5 gets none of its advice');
  assert.equal(nb(said.adviceSaid({ code: 'leader_disk', broker: 5 }, words('fr'))), 'Regarder son disque, et les brokers de la même machine.', 'the broker alone says nothing more');
});

test('as usual: one rule, 1.3 times or within 1 ms', () => {
  assert.deepEqual([[1.69, 1.3], [1.7, 1.3], [2.6, 2], [3, 2], [15, 2], [14, 10]].map(([m, u]) => said.asUsual(m, u)), [true, true, true, false, false, false]);
  assert.equal(said.asUsual(undefined, 2), false);
  assert.equal(nb(said.habitSaid(15, 2, 'ok', 20, words('fr'))), 'd’habitude 2 ms');
});

test('the batches of the head: one decimal under 10 a second, never 0 for 0.4', () => {
  const lots = (n: number, lang: Lang = 'fr') => nb(said.writeTop({ ...base, lots: n }, words(lang)).items.find((i) => i.id === 'lots')!.valeur);
  assert.equal(lots(0.4), '0,4 lots/s');
  assert.equal(lots(0.4, 'en'), '0.4 batches/s');
  assert.equal(lots(9.96), '10 lots/s');
  assert.equal(lots(1153), '1 153 lots/s');
});
