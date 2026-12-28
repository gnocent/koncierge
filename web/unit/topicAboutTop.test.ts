import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import test from 'node:test';
import type { TopicDetail } from '../src/lib/api/topics';
import type { Words } from '../src/pages/topic/about/top.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { fr } = await import('../src/lib/i18n/topicAbout.ts');
const { topline } = await import('../src/pages/topic/about/top.ts');

const t = (key: string, p: Record<string, unknown> = {}) => (key === 'desc.set.diff' ? '≠ défaut' : fr[key as keyof typeof fr]).replace(/\{(\w+)\}/g, (_, k) => String(p[k]));
const words = { t, tn: (key: string, n: number, p: object = {}) => t(`${key}.${n > 1 ? 'other' : 'one'}`, { n, ...p }) } as unknown as Words;
const detail = (summary: object, more: object = {}) => ({ summary: { partitions: 1, replication: 3, min_isr: 2, brokers: [1, 2, 3], ...summary }, partitions: [{ id: 0, replicas: [1, 2, 3], isr: [1, 2, 3], size: 10 }], ...more }) as unknown as TopicDetail;
const run = (o: Partial<Parameters<typeof topline>[0]> = {}) => topline({ detail: detail({}), producers: 1, readers: [{}], brokers: 6, config: { 'retention.ms': '-1', 'retention.bytes': '-1' }, narrow: false, words, ...o });
const of = (r: ReturnType<typeof run>, id: string) => r.items.find((i) => i.id === id)!;

test('singulars, no limit and a message size not read', () => {
  const r = run();
  assert.equal(r.verdict.nom, '1 producteur, 1 lecteur');
  assert.equal(r.verdict.texte, '1 partition, 3 brokers sur 6');
  assert.equal(of(r, 'copies').libelle, '1 broker peut tomber');
  assert.deepEqual([of(r, 'retention').valeur, of(r, 'retention').libelle], ['gardé sans limite', 'sans limite de place']);
  assert.equal(of(r, 'message').indisponible, true);
});

test('compacted, stopped readers, what is not measured is never 0', () => {
  const r = run({ detail: detail({ compacted: true }, { partitions: [{ id: 0, replicas: [1], isr: [1] }] }), producers: null, readers: [{ stopped: true }, { stopped: true }], config: null });
  assert.equal(of(r, 'retention').valeur, 'compacté');
  assert.equal(of(r, 'size').indisponible, true);
  assert.equal(r.verdict.nom, 'Ses lecteurs sont arrêtés');
  assert.match(run({ producers: null, readers: [] }).verdict.nom, /Producteurs pas comptés, aucun lecteur/);
});

test('at a past date what is known live only is a dash', () => {
  const r = run({ at: 1 });
  for (const id of ['retention', 'size', 'message']) assert.equal(of(r, id).indisponible, true, id);
});

test('a figure fed by a setting of the topic itself says so', () => {
  const r = run({ own: new Set(['retention.ms', 'max.message.bytes']), config: { 'retention.ms': '-1', 'retention.bytes': '-1', 'max.message.bytes': '1000' } });
  assert.deepEqual(['retention', 'message', 'copies'].map((id) => of(r, id).bulle), ['≠ défaut', '≠ défaut', undefined]);
});

test('partitions offline are the verdict', () => {
  const r = run({ detail: detail({ offline: 3 }) });
  assert.deepEqual([r.verdict.niveau, r.verdict.nom], ['bad', '3 partitions hors ligne']);
});
