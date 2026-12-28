// The state of an object and « Que faire ? » about it, said from what the server serves: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { Judged, ServedAdvice } from '../src/lib/api/advice.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { electionDue, objectEtat, unsaidBy } = await import('../src/lib/objectAdvice.ts');
const own = await import('../src/lib/i18n/objectAdvice.ts');
const parts = await import('../src/lib/i18n/topicParts.ts');
const board = await import('../src/lib/i18n/topicsBoard.ts');

const words: Record<string, string> = { ...parts.fr, ...board.fr, ...own.fr };
const fill = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), words[key] ?? `?${key}`);
type Opts = Parameters<typeof objectEtat>[2];
const tr: Opts['tr'] = {
  t: (key, vars) => fill(key, vars),
  tn: (key, n, vars = {}) => fill(`${key}.${n <= 1 ? 'one' : 'other'}`, { ...vars, n }),
  num: (n) => `${n}`,
  since: (ms) => `@${ms}`,
  lang: 'fr',
};
const opts = (over: Partial<Opts> = {}): Opts => ({ href: (to) => `/${to.to}`, gesture: () => () => {}, tr, ...over });
const bad = (advice?: ServedAdvice[], code = 'late'): Judged => ({ state: { level: 'bad', code }, advice });
const said = (served: Judged, over: Partial<Opts> = {}) => objectEtat(served, 'topic', opts(over)).conseils?.map((c) => c.texte);
const one = (a: ServedAdvice) => said(bad([a]))?.[0];

test('the topics of the table', () => {
  assert.deepEqual(said(bad([{ code: 'add_members', group: 'fraud-scoring-consumer', members: 3, need: 4 }, { code: 'leaders_away', partitions: [9] }])), [
    'fraud-scoring-consumer lit moins vite qu’on n’écrit : lui ajouter des membres, 4 au lieu de 3.',
    'Le leader de p9 n’est pas à sa place.',
  ]);
  assert.equal(one({ code: 'restart_reader', group: 'legacy-order-importer', erased: true }), 'Relancer un membre de legacy-order-importer, ou supprimer ce consumer group s’il ne sert plus : la rétention efface ses messages avant qu’il les lise.');
  assert.deepEqual(said({ state: { level: 'mute', code: 'no_reader' }, advice: [{ code: 'no_reader', compacted: true, bytes: 71 * 1024 ** 3, team: 'Données' }, { code: 'leaders_away', partitions: [11] }] }), [
    'Confirmer que ce topic sert encore : compacté, il ne se vide jamais de lui-même. Le supprimer libérerait 71 Gio.',
    'Le leader de p11 n’est pas à sa place.',
  ]);
  const ok: Judged = { state: { level: 'ok', code: 'ok', calm: 'nothing' }, advice: [{ code: 'heavy', partitions: [0, 1], share: 0.326 }] };
  assert.deepEqual(said(ok), ['Ajouter des partitions n’aiderait pas : p0 et p1 portent 33 % des messages produits.']);
  assert.deepEqual(said({ state: { level: 'ok', code: 'ok', calm: 'usual' }, advice: [{ code: 'leaders_away', partitions: [5, 17] }] }), [
    'Rien à faire : il est écrit et lu comme d’habitude.',
    '2 leaders ne sont pas à leur place.',
  ]);
});

test('the other codes of a topic', () => {
  assert.equal(one({ code: 'offline', partitions: [2], brokers: [5], safe: true }), 'Ouvrir le broker 5 : il peut rouvrir p2 sans perte.');
  assert.equal(one({ code: 'offline', partitions: [2, 3], brokers: [5] }), 'Ouvrir le broker 5 : p2 et p3 n’ont plus de leader, perte possible.');
  assert.equal(one({ code: 'under_min_isr', partitions: [1, 2, 3], brokers: [5] }), 'Relancer le broker 5 : 3 partitions refusent les écritures acks=all, faute de copies à jour.');
  assert.equal(one({ code: 'under_min_isr', partitions: [1] }), 'Ajouter des copies à jour : 1 partition refuse les écritures acks=all, faute de copies à jour.');
  assert.equal(one({ code: 'extend_retention', group: 'g', age_ms: 7_200_000, kept_ms: 86_400_000 }), 'Allonger la rétention, ou ajouter des membres à g : il a 2 h 00 de retard pour 1 j gardés.');
  assert.equal(one({ code: 'extend_retention', group: 'g', kept_ms: 86_400_000 }), 'Allonger la rétention, ou ajouter des membres à g : la rétention va le rattraper.');
  assert.equal(one({ code: 'restart_reader', group: 'g', unsure: true, erased: true, since: 5 }), 'Vérifier que g tourne encore : sa position n’avance plus depuis @5.');
  assert.equal(one({ code: 'repair_connector', connector: 's3', connect: 'c', since: 5 }), 'Réparer le connecteur s3, arrêté depuis @5.');
  assert.match(one({ code: 'add_members', group: 'g', members: 3, need: 6, capped: true })!, /6 au lieu de 3, le plus que ses partitions permettent/);
  assert.match(one({ code: 'add_members', group: 'g', members: 6, need: 6, capped: true })!, /un membre par partition/);
  assert.match(one({ code: 'add_members', group: 'g', members: 2, need: 3, connector: 's3' })!, /des tâches, 3 au lieu de 2/);
  assert.equal(one({ code: 'look_members', group: 'g' }), 'g lit en retard.');
  const machine = { code: 'look_machine', group: 'fraud-scorer', host: '10.178.110.62' } as const;
  assert.equal(one({ ...machine, share: 0.52 }), 'Regarder la machine 10.178.110.62, chez fraud-scorer : elle lit la moitié de ce qui lui arrive.');
  assert.match(one({ ...machine, share: 0.8 })!, /elle lit 80 % de/);
  assert.match(one(machine)!, /rien ne lui arrive, mais du retard lui reste/);
  assert.match(one({ code: 'look_members', group: 'g', pace: 'faster' })!, /^Attendre/);
  assert.equal(one({ code: 'under_replicated', copies: 2, brokers: [3] }), 'Ouvrir le broker 3 : ses 2 copies de ce topic sont en retard.');
  assert.equal(one({ code: 'watch', group: 'g', age_ms: 60_000 }), 'Surveiller g : il a 1 min de retard.');
  assert.equal(one({ code: 'watch', silent: true }), 'Vérifier ses producteurs : plus rien n’est écrit.');
  assert.equal(one({ code: 'no_reader' }), 'Confirmer que ce topic sert encore : personne ne le lit.');
  assert.equal(one({ code: 'rack_rule', partitions: [4] }), 'La règle des racks n’est pas tenue : p4.');
});

test('not judged never says « nothing to do »', () => {
  for (const served of [{}, { state: { level: 'ok', code: 'ok' } }, bad(undefined, 'unmeasured')] as Judged[]) {
    const e = objectEtat(served, 'topic', opts());
    assert.deepEqual(e.conseils, []);
    assert.equal(e.rien, words['oadv.unjudged']);
  }
  // Judged, nothing to do, and the server says what to write.
  const calm = objectEtat({ state: { level: 'ok', code: 'ok', calm: 'nothing' }, advice: [] }, 'topic', opts());
  assert.deepEqual(calm.conseils, [{ texte: 'Rien à faire pour l’instant.', texteTestid: 'topic-advice-none' }]);
  assert.equal(calm.rien, undefined);
});

test('the pill', () => {
  const pill = (kind: 'topic' | 'broker', level: 'ok' | 'bad' | 'mute', code: string) => {
    const e = objectEtat({ state: { level, code }, advice: [] }, kind, opts());
    return [e.niveau, e.texte];
  };
  assert.deepEqual(pill('topic', 'bad', 'late'), ['bad', 'Lu en retard']);
  assert.deepEqual(pill('topic', 'bad', 'abandoned'), ['bad', 'Lecteur arrêté']);
  assert.deepEqual(pill('topic', 'ok', 'ok'), ['ok', 'Sain']);
  assert.deepEqual(pill('broker', 'mute', 'silent'), ['mute', 'Ne répond plus']);
});

test('links, gestures, notices and the line of a tab', () => {
  const served = bad([{ code: 'add_members', group: 'g', members: 1, need: 2 }, { code: 'leaders_away', partitions: [9] }]);
  const e = objectEtat(served, 'topic', opts());
  assert.equal(e.conseils?.[0].href, '/members');
  assert.equal(e.conseils?.[0].lien, 'Ses membres ↗');
  assert.equal(e.conseils?.[1].action?.texte, 'Préparer son retour');
  assert.equal(e.conseils?.[1].testid, 'dist-elect');
  // The tab on screen gets no link, and who cannot write no gesture.
  const shut = objectEtat(served, 'topic', opts({ href: () => undefined, gesture: undefined }));
  assert.equal(shut.conseils?.[0].href, undefined);
  assert.equal(shut.conseils?.[1].action, undefined);
  const calm: Judged = { state: { level: 'ok', code: 'ok', calm: 'usual' }, advice: [] };
  assert.deepEqual(said(calm, { notices: [{ texte: 'n' }] }), ['n']);
  assert.deepEqual(said(calm, { own: [{ texte: 'p' }] }), ['Rien à faire : il est écrit et lu comme d’habitude.', 'p']);
  // « Nothing to do » is not said above a gesture of the tab.
  assert.deepEqual(said(calm, { own: [{ texte: 'p', href: '/x' }] }), ['p']);
});

const sheet = await import('../src/lib/i18n/healthBroker.ts');
const place = await import('../src/lib/i18n/placeBoard.ts');
Object.assign(words, sheet.fr, place.fr);
type Kind = 'broker' | 'machine' | 'rack';
const at = (kind: Kind, a: ServedAdvice) => objectEtat({ state: { level: 'warn', code: 'watch' }, advice: [a] }, kind, opts({ now: Date.UTC(2026, 11, 24) })).conseils![0];
const tells = (kind: Kind, a: ServedAdvice) => at(kind, a).texte;

test('a broker', () => {
  const move: ServedAdvice = { code: 'move', topic: 'web.clickstream.raw.v1', partition: 0, from: 3, to: 1, quiet: true };
  assert.equal(tells('broker', move), 'Rien d’urgent : rien ne sature. Pour l’alléger, déplacer la partition 0 de web.clickstream.raw.v1 vers le broker 1.');
  assert.equal(at('broker', move).action?.texte, 'Préparer');
  assert.equal(tells('broker', { code: 'give_replicas', broker: 7, from: 5, replicas: 96, quiet: true }), 'Il ne porte aucun réplica. Lui en donner du broker 5, du même rack : il en porte 96.');
  const host: ServedAdvice = { code: 'check_host', host: 'kafka-c', port: 9094, broker: 11, since: 7 };
  assert.equal(tells('broker', host), 'Vérifier kafka-c:9094 : Koncierge ne le joint plus depuis @7. Les autres brokers, si : aucun réplica hors ISR.');
  assert.equal(at('broker', host).texteTestid, 'broker-mute-banner');
  assert.equal(tells('broker', { ...host, out_of_isr: 4 }), 'Vérifier kafka-c:9094 : Koncierge ne le joint plus depuis @7. 4 réplicas sont hors ISR.');
  assert.equal(tells('broker', { code: 'restart_group', group: 'legacy-archiver', since: 5 }), 'Redémarrer legacy-archiver, arrêté depuis @5.');
  const full = Date.UTC(2026, 11, 31);
  assert.equal(tells('broker', { code: 'cut_retention', topic: 'payments.events.v1', share: 0.397, full_at: full, broker: 1 }), 'Réduire la rétention de payments.events.v1, 40 % de ce qu’il garde : il sera plein dès le 31/12.');
  assert.equal(tells('broker', { code: 'cut_retention', topic: 'x', share: 0.67, full_at: full, after: 's3', broker: 1 }), 'Puis réduire la rétention de x, 67 % de ce qu’il garde : plein dès le 31/12. Avant, il perdrait ses non lus.');
  assert.equal(at('broker', { code: 'cut_retention', topic: 'x', min_ms: 172_800_000, group: 'g', age_ms: 7_200_000 }).bulle, 'Pas moins de 2 j : g a 2 h 00 de retard.');
  assert.equal(tells('broker', { code: 'late_copies', replicas: 2, from: 5 }), 'Regarder le broker 5 : ce qu’il envoie ici ne suit plus, le reste si.');
  assert.equal(tells('broker', { code: 'restart', host: 'h', brokers: [3] }), 'Relancer Kafka sur h. En attendant, ses partitions ont une copie de moins.');
  assert.equal(tells('broker', { code: 'leaders_away', n: 3 }), '3 leaders ne sont pas à leur place.');
  assert.equal(tells('broker', { code: 'free_disk', broker: 2 }), 'Libérer de la place sur le broker 2.');
});

test('a machine and a rack', () => {
  assert.equal(tells('machine', { code: 'give_leaders', broker: 3, topic: 'x', leaders: 16, to: 'rack', quiet: true }), 'Rien d’urgent : rien ne sature. Rendre des leaders aux autres racks : le broker 3 mène 16 partitions de x.');
  assert.equal(tells('rack', { code: 'move', topic: 'x', partition: 4, from: 1, to: 12 }), 'Pour alléger le broker 1, déplacer la partition 4 de x vers le broker 12.');
  assert.equal(tells('machine', { code: 'give_replicas', broker: 7, from: 5, replicas: 96 }), 'Donner des réplicas au broker 7, qui n’en porte aucun : le broker 5 en porte 96.');
  const only: ServedAdvice = { code: 'only_copy', topic: 'x', n: 4, alone: true };
  assert.equal(tells('machine', only), 'Ne pas l’arrêter : 4 partitions de x n’ont de copie que sur elle.');
  assert.equal(tells('rack', only), 'Ne pas l’arrêter : 4 partitions de x n’ont de copie que sur lui.');
  assert.equal(tells('machine', { ...only, alone: false, wait: 5, rack: 'r2' }), 'Ne pas l’arrêter avant le retour du broker 5, dans le rack r2 : 4 partitions de x n’ont pas d’autre copie à jour.');
  assert.equal(tells('rack', { code: 'read_only', n: 2 }), 'Ne pas l’arrêter : 2 partitions passeraient en lecture seule.');
  assert.equal(tells('rack', { code: 'quorum' }), 'Ne pas l’arrêter : le quorum des contrôleurs serait perdu.');
  assert.equal(tells('machine', { code: 'check_host', host: 'kafka-c', broker: 11, since: 7 }), 'Vérifier kafka-c, broker 11 : Koncierge ne le joint plus depuis @7. Les autres brokers, si : aucun réplica hors ISR.');
  assert.equal(tells('machine', { code: 'restart', brokers: [1, 2] }), 'Relancer les brokers 1 et 2. D’ici là, ne rien arrêter dans les autres racks.');
});

test('what is calm in a broker, a machine, a rack', () => {
  const calm = (kind: Kind, code: string, n?: number) => objectEtat({ state: { level: 'ok', code: 'ok', calm: code, n }, advice: [] }, kind, opts()).conseils![0].texte;
  assert.equal(calm('broker', 'drained'), 'Rien à faire : il a été vidé exprès.');
  assert.equal(calm('broker', 'alike'), 'Rien à faire : il écrit comme ses voisins, et rien ne sature.');
  assert.equal(calm('broker', 'idle'), 'Rien à faire : rien ne sature.');
  assert.equal(calm('machine', 'can_stop'), 'Rien. Elle peut être arrêtée pour maintenance.');
  assert.equal(calm('rack', 'can_stop'), 'Rien. Il peut être arrêté pour maintenance.');
  assert.equal(calm('rack', 'no_more', 2), 'Rien de plus ne se perdrait ; réparer d’abord les 2 partitions déjà hors ligne.');
  assert.equal(calm('machine', 'unknown_stop', 1), 'Pas su : 1 broker de cette machine n’est pas lu.');
  assert.equal(calm('machine', 'unknown_stop'), 'Ne rien conclure : l’effet d’un arrêt n’est pas su en entier.');
});

test('a reading banner leaves when the advice says the same: a mute broker is not dated twice', () => {
  const notices = ['broker-fenced', 'broker-stale', 'broker-mute-banner'].map((texteTestid) => ({ texte: texteTestid, texteTestid }));
  const left = (advice?: ServedAdvice[]) => unsaidBy(notices, advice).map((c) => c.texteTestid);
  assert.deepEqual(left([{ code: 'check_host', host: 'kafka-c', port: 9094, broker: 11, since: 1 }]), ['broker-fenced']);
  assert.deepEqual(left([{ code: 'network' }]), ['broker-stale', 'broker-mute-banner']);
  assert.equal(left(undefined).length, 3);
});

test('a stopped reader is named, with the others counted', () => {
  assert.equal(one({ code: 'reader_stopped', group: 'legacy-archiver', since: 7 }), 'legacy-archiver ne lit plus depuis @7 : le relancer, ou le supprimer s’il ne sert plus.');
  assert.equal(one({ code: 'reader_stopped', group: 'g', n: 2 }), 'g ne lit plus : le relancer, ou le supprimer s’il ne sert plus. Et 2 autres lecteurs arrêtés.');
  assert.equal(one({ code: 'reader_stopped', group: 'g', since: 7, unsure: true }), 'Vérifier que g tourne encore : sa position n’avance plus depuis @7.');
  assert.equal(objectEtat(bad([{ code: 'reader_stopped', group: 'g' }]), 'topic', opts()).conseils![0].href, '/members');
});

test('a processor not measured is said, never that nothing saturates', () => {
  const told = (no_agent?: boolean) => objectEtat({ state: { level: 'ok', code: 'ok', calm: 'cpu_unknown', no_agent }, advice: [] }, 'broker', opts()).conseils?.map((c) => c.texte);
  assert.deepEqual(told(true), ['Rien à faire, d’après ce qui est mesuré. Ni processeur ni mémoire : sa machine n’a pas d’agent.']);
  assert.deepEqual(told(), ['Rien à faire, d’après ce qui est mesuré. Processeur ou mémoire pas mesurés.']);
});

test('the election of the leaders, read from the problems, is added only to a judged object', () => {
  assert.equal(electionDue(undefined), false);
  assert.equal(electionDue([]), true);
  assert.equal(electionDue([{ code: 'leaders_away', n: 2 }]), false);
});

test('two reasons not to stop make one sentence, the gravest first', () => {
  const lines = (...advice: ServedAdvice[]) => objectEtat({ state: { level: 'bad', code: 'watch' }, advice }, 'machine', opts()).conseils!;
  const only: ServedAdvice = { code: 'only_copy', topic: 'x', n: 6, alone: true };
  const read: ServedAdvice = { code: 'read_only', n: 8 };
  const quorum: ServedAdvice = { code: 'quorum' };
  const [both, ...rest] = lines(only, read);
  assert.deepEqual(rest, []);
  assert.equal(both.texte, 'Ne pas l’arrêter : 6 partitions de x n’ont de copie que sur elle ; 8 autres passeraient en lecture seule.');
  assert.deepEqual([both.href === undefined, both.gras], [false, ['x']]);
  assert.equal(lines(read, quorum)[0].texte, 'Ne pas l’arrêter : le quorum des contrôleurs serait perdu, et 8 partitions passeraient en lecture seule.');
  assert.equal(lines({ ...read, n: 1, wait: 5, rack: 'r2' }, quorum)[0].texte, 'Ne pas l’arrêter avant le retour du broker 5, dans le rack r2 : le quorum des contrôleurs serait perdu, et 1 partition passerait en lecture seule.');
  assert.equal(lines(only, quorum)[0].texte, 'Ne pas l’arrêter : 6 partitions de x n’ont de copie que sur elle ; le quorum des contrôleurs serait perdu.');
});

test('two sentences about partitions without a leader carry one identifier each', () => {
  const served = bad([{ code: 'offline', partitions: [2], brokers: [1] }, { code: 'offline', partitions: [3], brokers: [4], safe: true }]);
  assert.deepEqual(objectEtat(served, 'topic', opts()).conseils?.map((c) => c.texteTestid), ['topic-leaderless', 'topic-leaderless-more']);
});
