// The path of a write through a broker and what the head of its Health tab says of it, on every case of `writesCase` (broker 3): `npm run test:unit`.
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
const path = await import('../src/pages/health/broker/writePath.ts');
const top = await import('../src/lib/writes/broker.ts');
const { fr, en } = await import('../src/lib/i18n/writes.ts');
const { CASES, ONE, writesCase } = await import('../e2e/writes-cases.ts');

const CATALOGUES: Record<'fr' | 'en', Record<string, string>> = { fr, en };
const words = (lang: 'fr' | 'en') => {
  const t = (key: string, vars: Record<string, string | number> = {}) => {
    prefs.lang = lang;
    return Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), CATALOGUES[lang][key] ?? `?${key}`);
  };
  return { t, tn: (key: string, n: number, vars: Record<string, string | number> = {}) => t(`${key}.${(lang === 'fr' ? n <= 1 : n === 1) ? 'one' : 'other'}`, { n, ...vars }) };
};
const AT = Date.UTC(2026, 11, 28, 13, 5);
const flat = (s: string) => s.replaceAll('\u00a0', ' ').replaceAll('\u202f', ' ');
const brokerOf = (kind: (typeof CASES)[number], id = ONE) => {
  const w = writesCase(kind, AT);
  return { w, b: w.brokers!.find((x) => x.id === id)! };
};

test('the scale is the smallest that holds the duration', () => {
  assert.deepEqual([1.3, 20, 21, 40, 60, 110, 250, 251, 999, 1000].map(path.scaleOf), [20, 20, 60, 60, 60, 120, 250, 500, 1000, 1000]);
  assert.ok(path.markStep(20) >= 5 && path.markStep(1000) <= 250);
});

test('every case: a model, feet and a rule in both languages, and no figure said 0 that is not known', () => {
  for (const lang of ['fr', 'en'] as const) {
    const wd = words(lang);
    for (const kind of CASES) {
      const w = writesCase(kind, AT);
      for (const b of w.brokers!) {
        const m = path.pathOf(b, w, null, AT);
        const feet = path.feetOf(m, wd, false);
        const ruler = path.rulerOf(m, path.columns(1131), 1131, wd);
        for (const f of Object.values(feet)) if (f && 'value' in f) assert.ok(!f.value.includes('?wr.') && !f.detail.includes('?wr.'), `${kind} ${b.id}`);
        if (m.mode !== 'full') assert.ok(ruler.silence && !ruler.segs.length, `${kind} ${b.id}: hatched`);
        else assert.equal(ruler.silence === null, Object.keys(m.steps).length > 0);
        const v = top.brokerWriteTop(w, b, wd, AT);
        assert.ok(v.verdict.nom && !/\?wr\.|\{/.test(v.verdict.nom + v.verdict.texte), `${kind} ${b.id} ${v.verdict.nom}, ${v.verdict.texte}`);
      }
    }
  }
});

test('slow: broker 3 waits for broker 5, which makes eight brokers wait; broker 5 is the one that is waited for', () => {
  const wd = words('fr');
  const three = brokerOf('slow', 3);
  const m = path.pathOf(three.b, three.w, null, AT);
  assert.equal(m.fault, 'copies');
  assert.equal(m.copies.waited, 5);
  // 5 takes 25 ms at home, the other followers under 1 ms.
  assert.equal(m.copies.leader, 25);
  assert.ok(m.copies.others! < 1);
  assert.match(flat(path.feetOf(m, wd, false).copies.detail), /25 ms chez lui/);
  assert.equal(m.max, 60);
  const tp = top.brokerWriteTop(three.w, three.b, wd, AT);
  assert.equal(tp.verdict.nom, 'Broker 3 attend broker 5');
  assert.equal(tp.target, 5);
  assert.equal(tp.items.find((i) => i.id === 'waiters')?.valeur, '8 brokers');
  const five = brokerOf('slow', 5);
  assert.equal(top.brokerWriteTop(five.w, five.b, wd, AT).verdict.nom, 'Broker 5 fait attendre 8 brokers');
  assert.equal(path.pathOf(five.b, five.w, null, AT).fault, 'leader');
  const calm = brokerOf('slow', 6);
  assert.equal(flat(top.brokerWriteTop(calm.w, calm.b, wd, AT).verdict.nom), 'Broker 6 attend broker 5');
});

test('the causes without a name, the queue, the leader, the response, the quota, the silent agent', () => {
  const wd = words('fr');
  const nom = (k: (typeof CASES)[number]) => top.brokerWriteTop(brokerOf(k).w, brokerOf(k).b, wd, AT).verdict;
  assert.equal(nom('unnamed').nom, 'Les copies sont lentes');
  assert.ok(path.pathOf(brokerOf('unnamed').b, brokerOf('unnamed').w, null, AT).copies.slow);
  assert.equal(nom('queue').nom, 'Les écritures font la queue');
  assert.equal(nom('queueFull').nom, 'Broker 3 n’en peut plus');
  assert.equal(nom('leader').nom, 'Broker 3 écrit lentement');
  assert.equal(path.pathOf(brokerOf('leader').b, brokerOf('leader').w, null, AT).copies.acks, false);
  assert.equal(nom('response').nom, 'Les réponses sortent mal');
  assert.equal(nom('throttled').nom, 'Un quota fait patienter');
  assert.equal(nom('throttled').niveau, 'warn');
  assert.equal(nom('silent').nom, 'Broker 3 ne se mesure plus');
  assert.equal(nom('calm' as never).niveau, 'ok');
  const cpu = path.pathOf(brokerOf('queueUnknown').b, brokerOf('queueUnknown').w, null, AT);
  assert.equal(cpu.cpu, null);
  assert.equal(path.feetOf(cpu, wd, false).leader.detail, 'processeur –');
});

test('a silent agent: everything hatched, the duration unknown and the sentence with the date', () => {
  const wd = words('fr');
  const { w, b } = brokerOf('silent');
  const m = path.pathOf(b, w, { since: AT - 3_600_000 }, AT);
  assert.equal(m.mode, 'silent');
  assert.equal(path.feetOf(m, wd, false).producers.value, '–');
  assert.match(path.rulerOf(m, path.columns(1131), 1131, wd).silence!, /ne répond plus depuis \d\d:\d\d/);
});

test('more than seven followers: small squares that all fit', () => {
  const g = path.grid(95, 160, 42);
  assert.ok(g.s >= 3 && g.cols * Math.floor(42 / (g.s + 2.5)) >= 95);
});

test('the cause that is fast itself still makes the others wait (case common)', async () => {
  const wd = words('fr');
  const c = brokerOf('common');
  const v = top.brokerVerdict(c.w, c.b, wd);
  assert.equal(c.b.state, 'ok');
  assert.equal(flat(v.nom), 'Broker 3 fait attendre 2 brokers');
  assert.equal(v.niveau, 'warn');
  assert.match(v.texte, /copies arrivent tard/);
  assert.ok(!/suiveur/.test(v.texte));
  // The head does not say it twice, and the advice is the one the waiting brokers carry.
  assert.equal(top.brokerWriteTop(c.w, c.b, wd, AT).items.find((i) => i.id === 'waiters'), undefined);
  assert.equal((await import('../src/pages/health/broker/writeSteps.ts')).adviceOf(c.w, c.b)?.code, 'follower');
  // The broker 5 of `slow` makes the others wait: the figure « 8 brokers » is in its verdict, not repeated.
  const five = brokerOf('slow', 5);
  assert.equal(top.brokerWriteTop(five.w, five.b, wd, AT).items.find((i) => i.id === 'waiters'), undefined);
});

test('the words of the small steps are not written where the segments leave no room at their right', () => {
  const wd = words('fr');
  const b = { id: 1, state: 'ok', mean_ms: 20, usual_ms: 20, steps: { leader: 19.4, queue: 0.2, copies: 0.2, response: 0.2 } } as never;
  const w = { at: AT, live: true, state: 'ok', limit_ms: 20, brokers: [b] } as never;
  const m = path.pathOf(b, w, null, AT);
  assert.equal(path.rulerOf(m, path.columns(1131), 1131, wd).small, null);
  // With room, they are still said.
  const calm = brokerOf('calm');
  assert.ok(path.rulerOf(path.pathOf(calm.b, calm.w, null, AT), path.columns(1131), 1131, wd).small !== null);
});

const calmBroker = (more: Record<string, unknown> = {}) => ({ id: 2, state: 'ok', mean_ms: 15, usual_ms: 2, p99_ms: 18, steps: { queue: 0.5, leader: 1, copies: 13, response: 0.5 }, ...more }) as never as import('../src/lib/api/writes.ts').WriteBroker;
const slowWorld = (b: import('../src/lib/api/writes.ts').WriteBroker) =>
  ({ at: AT, live: true, state: 'slow', limit_ms: 20, cause: { broker: 5, step: 'copies', waiting: [2, 3, 4] }, brokers: [b, { id: 3, state: 'slow', step: 'copies', waits_for: 5, mean_ms: 40 }, { id: 4, state: 'slow', step: 'copies', waits_for: 5, mean_ms: 40 }, { id: 5, state: 'slow', mean_ms: 30, steps: { leader: 25 } }] }) as never as import('../src/lib/api/writes.ts').Writes;

test('a broker under the limit that waits for another: a note, its copies come late, not « as usual » and not « all up to date »', () => {
  for (const lang of ['fr', 'en'] as const) {
    const wd = words(lang);
    const b = calmBroker({ waits_for: 5 });
    const w = slowWorld(b);
    const v = top.brokerVerdict(w, b, wd);
    assert.equal(v.niveau, 'note');
    assert.match(flat(v.nom), lang === 'fr' ? /^Broker 2 attend broker 5$/ : /^Broker 2 waits for broker 5$/);
    assert.match(flat(v.texte), /20 ms/);
    const tp = top.brokerWriteTop(w, b, wd, AT);
    assert.deepEqual(tp.items.map((i) => i.id), ['mean', 'p99', 'waiters']);
    assert.match(flat(tp.items[0].libelle), /2 ms/);
    const m = path.pathOf(b, w, null, AT);
    assert.equal(m.same, false);
    assert.equal(m.copies.waited, 5);
    const copies = path.feetOf(m, wd, false).copies;
    assert.match(copies.value, /5/);
    assert.ok(!copies.warn, 'late, not amber');
    assert.equal(path.feetOf(path.pathOf(calmBroker({ waits_for: 5, state: 'slow', step: 'copies' }), w, null, AT), wd, false).copies.warn, true);
  }
  // Without waiting: « as usual » only within 1.3 times, else the duration with its habit.
  const alone = calmBroker();
  const w = slowWorld(alone);
  assert.deepEqual(top.brokerWriteTop(w, alone, words('fr'), AT).items.map((i) => i.id), ['mean', 'p99']);
  const near = calmBroker({ mean_ms: 2.5 });
  assert.deepEqual(top.brokerWriteTop(slowWorld(near), near, words('fr'), AT).items.map((i) => i.id), ['usual', 'p99']);
  assert.equal(path.pathOf(calmBroker({ mean_ms: 14, usual_ms: 10 }), w, null, AT).same, false);
});

test('a long write whose longest step is the copies and that no broker explains: « slow, all of them », without amber', () => {
  const b = calmBroker({ state: 'high', mean_ms: 30, usual_ms: 30, steps: { queue: 0.5, leader: 1, copies: 28, response: 0.5 }, fetchers: 1 });
  const w = { at: AT, live: true, state: 'high', brokers: [b] } as never as import('../src/lib/api/writes.ts').Writes;
  const f = path.feetOf(path.pathOf(b, w, null, AT), words('fr'), false).copies;
  assert.equal(f.value, 'lentes, toutes');
  assert.ok(!f.warn);
});

test('a quota is the advice of the server, not a little waiting', () => {
  const wd = words('fr');
  const w = { at: AT, live: true, state: 'ok', brokers: [] } as never as import('../src/lib/api/writes.ts').Writes;
  const small = calmBroker({ mean_ms: 2, throttle_ms: 3 });
  assert.equal(top.brokerVerdict(w, small, wd).niveau, 'ok');
  assert.equal(path.pathOf(small, w, null, AT).producers.quota, false);
  assert.match(flat(path.feetOf(path.pathOf(small, w, null, AT), wd, false).producers.detail), /bridés 3 ms/);
  const quota = calmBroker({ mean_ms: 2, throttle_ms: 240, advice: { code: 'quota', broker: 2 } });
  assert.equal(top.brokerVerdict(w, quota, wd).niveau, 'warn');
  assert.equal(path.pathOf(quota, w, null, AT).producers.quota, true);
  assert.deepEqual(top.brokerWriteTop(w, quota, wd, AT).items.map((i) => i.id), ['mean', 'p99']);
});

test('« agent muet » only for a silent agent; an empty broker says its processor or nothing', () => {
  const wd = words('fr');
  const w = { at: AT, live: true, state: 'ok', brokers: [] } as never as import('../src/lib/api/writes.ts').Writes;
  const detail = (b: import('../src/lib/api/writes.ts').WriteBroker) => path.feetOf(path.pathOf(b, w, null, AT), wd, false).leader.detail;
  assert.equal(detail({ id: 2, state: 'silent' }), 'agent muet');
  assert.equal(detail({ id: 2, state: 'empty' }), '');
  assert.equal(detail({ id: 2, state: 'unknown' }), '');
  assert.equal(flat(detail({ id: 2, state: 'empty', cpu: 0.12 })), 'processeur 12 %');
});

test('the rule: not measured only when no step is known; known at 0, the rule and its marks; quiet, nothing to time', () => {
  const wd = words('fr');
  const w = { at: AT, live: true, state: 'ok', limit_ms: 20, brokers: [] } as never as import('../src/lib/api/writes.ts').Writes;
  const rule = (b: import('../src/lib/api/writes.ts').WriteBroker) => path.rulerOf(path.pathOf(b, w, null, AT), path.columns(1131), 1131, wd);
  assert.equal(rule(calmBroker({ steps: undefined })).silence, 'les étapes d’une écriture ne sont pas mesurées');
  assert.equal(rule(calmBroker({ steps: undefined, state: 'quiet' })).silence, 'peu d’écritures, rien à chronométrer');
  const zero = rule(calmBroker({ mean_ms: 0.4, usual_ms: 0.4, steps: { queue: 0, leader: 0, copies: 0, response: 0 } }));
  assert.equal(zero.silence, null);
  assert.ok(zero.ticks.length > 0 && zero.limit);
  assert.equal(flat(zero.small!.text), 'chaque étape prend moins de 1 ms');
});
