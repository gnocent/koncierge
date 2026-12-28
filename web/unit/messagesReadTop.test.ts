// What the reader of messages says at its head: the facts of a page, the verdict, the figures and the advice: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { Message, MessagePage } from '../src/lib/api/messages.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { factsOf, hasRead } = await import('../src/pages/messages/read/facts.ts');
const { topline, advice, refusedAdvice } = await import('../src/pages/messages/read/top.ts');
const { fr, en } = await import('../src/lib/i18n/messagesRead.ts');
const { marksOf } = await import('../src/pages/messages/read/back.ts');
const { plainText } = await import('../src/pages/messages/read/rows.ts');

const catalogue = fr as Record<string, string>;
const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? `?${key}`);
const words = { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { n, ...vars }) } as never;

const AT = 10_000_000;
const msg = (i: number, more: Partial<Message> = {}): Message => ({
  partition: i % 4, offset: i, timestamp: AT - 100_000 + i * 100, key: { text: `k-${i % 10}`, size: 3 }, value: { text: '{}', size: 2 }, size: 100 + i, shape: 0,
  meta: { compression: 'none', producer_id: 7 },
  cells: { currency: { kind: 'string', text: 'EUR' }, seq: { kind: 'number', text: String(i) } }, ...more,
});
const structure = {
  fields: [{ path: ['currency'], genre: 'text' as const }, { path: ['seq'], genre: 'number' as const }, { path: ['channel'], genre: 'object' as const }, { path: ['channel', 'name'], genre: 'text' as const }],
  shapes: [[0, 1, 2, 3], [0, 1]], changes: [], odd: { messages: 0, median: 0 },
};
const page = (items: Message[], more: Partial<MessagePage> = {}): MessagePage => ({ items, from: 0, next: 0, scanned: items.length, stopped: 'limit', structure, ...more });
const hundred = () => Array.from({ length: 100 }, (_, i) => msg(i, [3, 7, 11, 15].includes(i) ? { shape: 1, partition: 23 } : {}));
const unreadable = (i: number) => msg(i, { value: { text: '00', size: 2, undecoded: 'schema 57 unknown', format: 'binary' }, shape: undefined, cells: undefined });

const top = (p: MessagePage, topic = false, phase: Parameters<typeof topline>[0]['phase'] = { kind: 'read' }) => {
  const input = { phase, facts: factsOf(p), topic, words };
  return { ...topline(input), advice: advice(input) };
};
const plain = (v: unknown) => String(v).replace(/\s/g, ' ');
const said = (r: ReturnType<typeof top>) => [r.verdict.niveau, plain(r.verdict.nom), plain(r.verdict.texte)];
const item = (r: ReturnType<typeof top>, id: string) => r.items.find((i) => i.id === id)!;

test('four messages without a field, on p23, from one producer', () => {
  const f = factsOf(page(hundred()));
  assert.deepEqual(f.lacks, [{ shape: 1, messages: 4, fields: ['channel'], partitions: [23], producer: 7 }]);
  assert.deepEqual(f.same, [{ name: 'currency', text: 'EUR' }]);
  const r = top(page(hundred()));
  assert.deepEqual(said(r), ['warn', '100 messages lus, 4 à regarder', '4 sans channel, en p23']);
  assert.equal(r.advice, 'Regarder le producteur 7 : ses 4 messages, en p23, n’ont pas channel. Les autres l’ont.');
  assert.deepEqual(r.items.map((i) => i.testid), ['covered', 'size', 'shapes', 'keys'].map((i) => `messages-top-${i}`));
  assert.deepEqual([item(r, 'shapes').valeur, item(r, 'shapes').niveau, item(r, 'keys').valeur], ['2 formes', 'warn', '10']);
  // A form that a tenth of the messages have is not an odd one.
  assert.deepEqual(factsOf(page(Array.from({ length: 20 }, (_, i) => msg(i, i < 2 ? { shape: 1 } : {})))).lacks, []);
});

test('unreadable: counted to look at; a page of them says one sentence', () => {
  const r = top(page([msg(0), msg(1), unreadable(2)]));
  assert.deepEqual(said(r), ['warn', '3 messages lus, 1 à regarder', '1 illisible']);
  assert.equal(r.advice, 'Ouvrir un message illisible : sa raison y est dite.');
  assert.deepEqual(said(top(page([unreadable(0), unreadable(1)]))), ['bad', '2 messages lus', 'aucun n’est lisible']);
});

test('all masked: no form to tell, the fields said, the keys not counted', () => {
  const hidden = (i: number) => msg(i, { shape: undefined, cells: undefined, shape_masked: ['value'], masked: [{ path: 'key', rule: 'r1', method: 'mask', category: 'pii' }, { path: 'value', rule: 'r2', method: 'mask', category: 'pii' }] });
  const r = top(page([hidden(0), hidden(1)]));
  assert.deepEqual(said(r), ['ok', '2 messages lus', 'valeurs masquées en entier']);
  assert.deepEqual([item(r, 'shapes').indisponible, item(r, 'masked').valeur, item(r, 'keys').valeur, item(r, 'keys').libelle], [true, '2', '–', 'clés masquées']);
});

test('who read: unknown is not zero, a position not known leaves the total', () => {
  const items = [msg(0, { partition: 0, offset: 5 }), msg(1, { partition: 0, offset: 9 })];
  const absent = top(page(items), true);
  assert.deepEqual([item(absent, 'readers').valeur, item(absent, 'readers').indisponible, item(absent, 'readers').bulle], ['–', true, 'lecteurs inconnus']);
  assert.equal(item(top(page(items, { read_by: { at: AT, groups: [], positions: [], groups_total: 0 } }), true), 'readers').valeur, 'Aucun lecteur');
  const by = { at: AT - 100_000 + 6 * 60_000, groups: ['done', 'slow', 'lost'], positions: [{ partition: 0, commits: [10, 6, null] }], groups_total: 3 };
  assert.deepEqual([hasRead(by, 1, items[0]), hasRead(by, 1, items[1]), hasRead(by, 2, items[0])], [true, false, null]);
  const r = top(page(items, { read_by: by }), true);
  assert.deepEqual(said(r), ['bad', '1 message sur 2 pas lu', 'par slow']);
  assert.deepEqual([item(r, 'readers').valeur, item(r, 'readers').bulle], ['1 sur 2', 'Position inconnue : 1 consumer group, laissé hors du compte.']);
  const age = (ms: number) => top(page(items, { read_by: { ...by, at: items[1].timestamp + ms } }), true).verdict.niveau;
  assert.deepEqual([age(30_000), age(60_000), age(300_000)], ['ok', 'warn', 'bad']);
  // Off the tab of a topic, who reads is not told.
  assert.equal(top(page(items, { read_by: by })).verdict.niveau, 'ok');
});

test('each stop: complete, or incomplete and why', () => {
  for (const stopped of ['limit', 'end', 'until'] as const) assert.equal(top(page([msg(0)], { stopped })).verdict.niveau, 'ok', stopped);
  for (const stopped of ['scan', 'time', 'bytes', 'idle', 'disconnected', 'connecting', 'stopped'] as const) {
    const r = top(page([msg(0)], { stopped, scanned: 200 }));
    assert.deepEqual([r.verdict.niveau, r.verdict.nom], ['warn', '1 trouvés, lecture incomplète'], stopped);
    assert.ok(r.verdict.texte.endsWith(t(`mread.top.stopped.${stopped}`)), r.verdict.texte);
    const none = top(page([], { stopped }));
    assert.deepEqual([none.verdict.niveau, none.verdict.nom, none.items], ['warn', 'Rien trouvé, lecture incomplète', []], stopped);
  }
  const parts = top(page([msg(0)], { partitions_failed: [{ partition: 3, error: 'x' }] }));
  assert.equal(parts.verdict.niveau, 'warn');
  assert.match(parts.verdict.texte, /en échec : p3$/);
  assert.equal(top(page([msg(0)], { last: { asked: 100, offsets: 100, partitions: 4, unread: 2 } })).verdict.niveau, 'warn');
  assert.equal(top(page([])).verdict.nom, 'Rien trouvé');
});

test('refused, closed, running, failed: before anything that was read', () => {
  const p = page(hundred());
  assert.deepEqual(said(top(p, false, { kind: 'denied', why: 'rôle lecteur' })), ['bad', 'Lecture refusée', 'rôle lecteur']);
  assert.equal(top(p, false, { kind: 'closed', why: '' }).verdict.nom, 'Lecture fermée');
  assert.equal(top(p, false, { kind: 'failed', why: 'x' }).advice, null);
  assert.deepEqual(said(top(p, false, { kind: 'running', done: 15, total: 24 })), ['note', 'Lecture en cours', '15 partitions sur 24']);
});

test('both catalogues have the same keys', () => assert.deepEqual(Object.keys(en), Object.keys(fr)));

test('a refusal says what to ask for and whom', () => {
  const words = { t: (k: string, v?: object) => `${k} ${JSON.stringify(v)}`, tn: () => '' };
  assert.match(refusedAdvice('denied', 'prod', 'Paiements', words), /^mread\.refused\.adviceTeam .*Paiements/);
  assert.match(refusedAdvice('denied', 'prod', undefined, words), /^mread\.refused\.advice .*prod/);
  assert.match(refusedAdvice('closed', 'prod', 'Paiements', words), /^mread\.refused\.adviceClosed /);
});

test('the verdict says when the reading was made, with the day when it is not of today', () => {
  const say = (readAt?: number) => plain(topline({ phase: { kind: 'read' }, facts: factsOf(page(hundred())), topic: false, readAt, words }).verdict.texte);
  assert.match(say(Date.now()), / · lus à \d\d:\d\d$/);
  assert.match(say(Date.UTC(2026, 0, 5, 14, 2)), / · lus le 05\/01 à 14:02$/);
  assert.doesNotMatch(say(), /lus /);
});

test('where the reading ends is said against what was asked', () => {
  const at = (p: MessagePage, asked: Record<string, unknown>, next?: number) => { const v = topline({ phase: { kind: 'read' }, facts: factsOf(p), topic: false, words, asked: { merged: false, ...asked }, next }).verdict;
    return plain(`${v.texte} ${v.bulle ?? ''}`); };
  const ten = hundred().slice(0, 10);
  assert.match(at(page(ten), { until: AT }), /messages\.stopped\.limit/);
  assert.match(at(page(ten), { merged: true }), /messages\.stopped\.limit/);
  assert.doesNotMatch(at(page(ten), {}), /messages\.stopped/);
  assert.match(at(page(ten, { stopped: 'until' }), { until: AT }), /messages\.stopped\.until\b/);
  assert.match(at(page(ten, { stopped: 'until' }), { untilOffset: 9 }, 10), /messages\.stopped\.untilOffset/);
  assert.match(at(page(ten, { stopped: 'time' }), { until: AT }), /messages\.beforeEnd/);
  assert.match(at(page(ten), { group: 'billing', around: 5, partition: 0 }), /messages\.aroundFrom/);
});

test('the line that « around » points at is marked, the next one of a consumer group is named once', () => {
  const list = hundred().slice(0, 3);
  const spot = { partition: list[1].partition, offset: list[1].offset };
  assert.deepEqual(marksOf(list, undefined, spot).get(`${spot.partition}-${spot.offset}`), ['pivot']);
  assert.deepEqual(marksOf(list, spot, spot).get(`${spot.partition}-${spot.offset}`), ['next']);
});

test('the reason why no schema is counted is reachable when the value is hidden whole', () => {
  const hidden = hundred().slice(0, 3).map((m) => ({ ...m, shape: undefined, masked: [{ path: 'value', rule: 'r', method: 'full', category: 'c' }] }));
  const shapes = item(top(page(hidden, { stats: { sizes: { count: 0, median: 0, max: 0 }, schemas_masked: true } as never })), 'shapes');
  assert.match(String(shapes.bulle), /messages\.stats\.schemas\.masked/);
});

test('a message that is not JSON among JSON ones is counted by the verdict, and its line has its text', () => {
  const items = [...hundred().slice(0, 3), msg(50, { cells: undefined, shape: undefined, value: { text: 'hello', size: 5, format: 'string' } })];
  assert.equal(factsOf(page(items)).plain, 1);
  assert.match(said(top(page(items)))[2], /mread\.top\.plain|pas en JSON/);
  assert.deepEqual(items.map(plainText), [false, false, false, true]);
  assert.equal(factsOf(page([items[3]])).plain, 0);
});

test('forms that the server withdrew are said too many, never « without schema »', () => {
  const items = hundred().map((m) => ({ ...m, shape: undefined }));
  const tile = top(page(items, { structure: { ...structure, shapes: [], too_many: true } })).items.find((i) => i.id === 'shapes')!;
  assert.equal(tile.libelle, 'trop de formes');
  assert.equal(tile.valeur, '–');
});

test('a field that changes type is not « they look alike »', () => {
  const words = { t: (k: string, p: { field?: string } = {}) => `${k} ${p.field ?? ''}`.trim(), tn: (k: string) => k };
  const facts = { count: 2, lacks: [], unreadable: [], broken: [], notJson: 0, stopped: 'limit', failed: [], unreadPartitions: 0, retyped: [{ field: 'seq', types: [] }] };
  assert.equal(advice({ phase: { kind: 'read' }, facts, words } as unknown as Parameters<typeof advice>[0]), 'mread.advice.retyped seq');
});

// Ten forms with a tenth of the messages each, every one without the fields of the others.
const manyFields = Array.from({ length: 10 }, (_, i) => ({ path: [`f${i}`], genre: 'text' as const }));
const varied = { ...structure, fields: manyFields, shapes: manyFields.map((_, i) => [i]) };
const journal = () => Array.from({ length: 100 }, (_, i) => msg(i, { shape: i < 19 ? 0 : i % 10 }));

test('documents of no common shape: nothing to look at for its form, said neutrally', () => {
  const p = page(journal(), { structure: varied });
  const f = factsOf(p);
  assert.deepEqual([f.variable, f.lacks, f.toLook], [true, [], 0]);
  const r = top(p);
  assert.deepEqual(said(r), ['note', '100 messages lus', '10 formes de document, aucune ne domine']);
  assert.equal(r.advice, 'Rien : chaque document a sa propre forme.');
  assert.deepEqual([item(r, 'shapes').valeur, item(r, 'shapes').niveau], ['10 formes', undefined]);
  assert.equal((en as Record<string, string>)['mread.advice.variable'], 'Nothing to do: each document has its own shape.');
});

test('one common shape with an exception is still to look at; a broken JSON stays so among variable documents', () => {
  assert.equal(factsOf(page(hundred())).variable, false);
  assert.equal(top(page(hundred())).verdict.niveau, 'warn');
  const items = journal();
  items[3] = msg(3, { shape: undefined, cells: undefined, value: { text: '{"a', size: 3 }, invalid_json: { line: 1, column: 3 } });
  const r = top(page(items, { structure: varied }));
  assert.deepEqual(said(r), ['warn', '100 messages lus, 1 à regarder', '1 JSON cassé']);
  assert.equal(r.advice, fr['mread.advice.broken']);
});

test('on the tab of a topic, a reading with nothing to look at leaves « nothing to do » to the topic', () => {
  const same = page(Array.from({ length: 100 }, (_, i) => msg(i)));
  assert.equal(top(same, true).advice, null);
  assert.ok(top(same).advice);
});
