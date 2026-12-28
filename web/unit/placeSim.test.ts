// What a simulated stop says above the map: `npm run test:unit`.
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
const { simTop, topicsHit } = await import('../src/pages/place/map/sim.ts');

const words = { t: (k: string) => k, tn: (k: string, n: number) => `${k}:${n}` };
const stop = (offline: number, readOnly: number, under = 0) => ({ offline_added: offline, under_min_isr_added: readOnly, under_replicated: under, leaders_moved: 7 }) as never;

test('the verdict says the worst that the stop would do', () => {
  assert.equal(simTop(stop(2, 3), 'a', words).verdict.nom, 'pb.sim.offline:2');
  assert.equal(simTop(stop(0, 3), 'a', words).verdict.nom, 'pb.sim.readOnly:3');
  assert.deepEqual([simTop(stop(0, 0), 'a', words).verdict.nom, simTop(stop(0, 0), 'a', words).verdict.niveau], ['pb.sim.safe', 'ok']);
});

test('each figure has its own key, a level only above zero, and the copies lost are not counted twice', () => {
  const { items } = simTop(stop(1, 2, 10), 'a', words);
  assert.equal(new Set(items.map((i) => i.id)).size, items.length);
  assert.deepEqual(items.map((i) => i.niveau), [undefined, 'bad', 'bad', 'warn']);
  assert.equal(items[3].valeur, 'pb.partitions:7');
});

test('the topics at the mercy of the object are those its stop takes, not those of the cluster', () => {
  const tp = (offline_added: number, under_min_isr_added: number) => ({ offline_added, under_min_isr_added }) as never;
  assert.deepEqual(topicsHit({ topics: [tp(1, 0), tp(0, 2), tp(0, 0)], topics_total: 3 }), { n: 2, text: '2' });
  assert.deepEqual(topicsHit({ topics: [tp(1, 0)], topics_total: 140 }), { n: 1, text: '1+' });
  assert.equal(topicsHit({ topics: [tp(0, 0)], topics_total: 1 }), null);
  assert.equal(topicsHit({ topics: null, topics_total: 0 }), null);
});

test('no green when the quorum is lost or not known, when some is lost already, or at a past date', () => {
  const said = (more: object, past = false) => { const v = simTop({ ...(stop(0, 0) as object), ...more } as never, 'a', words, past).verdict; return [v.niveau, v.nom.split(':')[0]]; };
  assert.deepEqual(said({ quorum: { voters: 3, kept: 1, need: 2 } }), ['bad', 'pb.sim.quorumLost']);
  assert.deepEqual(said({ quorum: { voters: 3, kept: 0, need: 2, unknown: 3 } }), ['mute', 'pb.sim.unknown']);
  assert.deepEqual(said({ offline_before: 12 }), ['warn', 'pb.sim.noMore']);
  assert.deepEqual(said({}, true), ['note', 'pb.sim.safeThen']);
});

test('the server counts the topics hit when it can', () => {
  assert.deepEqual(topicsHit({ topics: [], topics_total: 500, topics_lost: 140 }), { n: 140, text: '140' });
});

test('what is not read comes before « already offline », and the counts are floors', () => {
  const said = (more: object) => simTop({ ...(stop(0, 0) as object), offline_before: 12, ...more } as never, 'a', words).verdict.nom;
  assert.equal(said({ min_unknown: 1 }), 'pb.sim.unknown');
  assert.equal(said({ quorum_unread: true }), 'pb.sim.unknown');
  const floor = simTop({ ...(stop(0, 0) as object), topics_unread: 2 } as never, 'a', { t: (k) => k, tn: (_k, _n, v) => String(v?.n) });
  assert.equal(floor.items[1]!.valeur, '≥ 0');
});

test('a broker stopped that is not read is not « nothing is lost »', () => {
  assert.equal(simTop(stop(0, 0), 'a', words, false, 1).verdict.niveau, 'mute');
});

test('a stop read at a past date says it', () => {
  assert.equal(simTop(stop(0, 0), 'a', words, true).verdict.texte, 'pb.sim.stillThen');
});
