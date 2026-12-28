// The five checks of a Streams application: each looks at its elements one by one and says what is wrong in two lines. A check that was
// not judged has no level. The single reader is judged on the anomalies, whatever the checks. Pure: the words are given, no Svelte, no DOM.
import type { StreamApp } from '../../lib/api/ecosystem';
import { bytes } from '../../lib/format.ts';
import { when } from '../../lib/groupSay.ts';
import { bare } from '../../lib/streamsDraw.ts';
import { spread, still, viewAt, type Words } from './facts.ts';

export interface Item { name: string; ok: boolean; /** Not measured: neither right nor wrong. */ unknown?: boolean; /** Copies of a store; null when not known. */ copies?: number | null; /** An instance that is gone. */ gone?: boolean; /** What its bubble says beyond its name. */ say?: string }
export type CheckId = 'copies' | 'compaction' | 'purge' | 'reader' | 'repartition' | 'instances';
export interface Check { id: CheckId; level: 'ok' | 'warn' | 'bad' | null; items: Item[]; say: string[] }

/** `why`: why the checks without a level were not judged. */
export function health(app: StreamApp, words: Words): { checks: Check[]; why: string } {
  const { t, tn } = words;
  const judged = !!app.checks && !app.computing;
  const of = (check: string) => (app.checks ?? []).filter((k) => k.check === check);
  const storeName = (topic: string) => app.stores.find((s) => s.changelog === topic)?.name ?? bare(topic, app.name, t);
  const short = (topic: string) => bare(topic, app.name, t);
  const check = (id: CheckId, level: Check['level'], items: Item[], say: string[] = []): Check => ({ id, level, items, say });
  const of_ = (n: number, m: number) => t('sapp.health.of', { n, m });

  const one = of('one_copy');
  const copies = (): Check => {
    const items = app.stores.map((s) => {
      const found = one.find((k) => k.topic === s.changelog);
      const single = !!found;
      const brokers = found?.brokers?.length ? found.brokers : undefined;
      const n = single ? 1 : (app.kept_state?.stores.find((k) => k.changelog === s.changelog)?.copies ?? null);
      const name = n === null ? s.name : tn('sapp.health.item.copies', n, { name: s.name });
      return { name, ok: n !== 1, unknown: n === null, copies: n, ...(brokers ? { say: `${name}, ${spread(brokers, { t, tn }).value}` } : {}) };
    });
    if (!judged) return check('copies', null, items);
    if (!app.stores.length) return check('copies', 'ok', items, [t('sapp.health.noState')]);
    if (one.length) {
      const proposed = one[0].copies;
      const second = one.length > 1 ? tn('sapp.health.oneCopy.more', one.length - 1) : proposed ? t('sapp.health.oneCopy.not', { n: proposed === 3 ? t('sapp.health.three') : proposed }) : t('sapp.health.oneCopy');
      return check('copies', 'bad', items, [storeName(one[0].topic), second]);
    }
    const unread = items.filter((i) => i.unknown).length;
    if (unread) return check('copies', null, items, [of_(items.length - unread, items.length), tn('sapp.health.uncopied', unread)]);
    const max = app.kept_state?.copies_max;
    const say = max && app.kept_state?.copies_min === max ? tn('sapp.health.ofCopies', max, { have: items.length, all: items.length }) : of_(items.length, items.length);
    return check('copies', 'ok', items, [say]);
  };

  const compaction = (): Check => {
    const raw = of('not_compacted');
    const items = app.stores.map((s): Item => {
      const ok = !raw.some((k) => k.topic === s.changelog);
      return { name: s.name, ok, ...(ok ? {} : { say: `${s.name} : ${t('sapp.detail.never')}` }) };
    });
    if (!judged) return check('compaction', null, items);
    if (!app.stores.length) return check('compaction', 'ok', items, [t('sapp.health.noState')]);
    if (raw.length) return check('compaction', 'warn', items, [storeName(raw[0].topic), t('sapp.health.raw')]);
    return check('compaction', 'ok', items, [of_(items.length, items.length)]);
  };

  const reps = app.repartitions;
  const purge = (): Check => {
    const stuck = of('repart_stuck');
    const items = reps.map((r): Item => {
      const found = stuck.find((k) => k.topic === r.topic);
      return { name: short(r.topic), ok: !found, ...(found ? { say: `${short(r.topic)} : ${still(found.since, app, words)}` } : {}) };
    });
    if (!judged) return check('purge', null, items);
    const k = stuck[0];
    if (k) return check('purge', 'warn', items, [k.value ? t('sapp.health.stuck', { topic: short(k.topic), size: bytes(k.value) }) : short(k.topic), t('sapp.health.stuck.text')]);
    return check('purge', 'ok', items, [of_(items.length, items.length)]);
  };

  const reader = (): Check => {
    const items = reps.map((r) => ({ name: short(r.topic), ok: !app.anomalies.some((a) => a.topic === r.topic) }));
    const thief = app.anomalies[0];
    if (thief) return check('reader', 'warn', items, [thief.group, t('sapp.health.thief', { topic: short(thief.topic) })]);
    // While the topology is being read, no repartition topic is not the same as none.
    return app.computing && !reps.length ? check('reader', null, items) : check('reader', 'ok', items, [of_(items.length, items.length)]);
  };

  const instances = (): Check => {
    const i = app.instances;
    if (!i?.known || !i.items) {
      return check('instances', null, [], [i?.why ? t(`streams.why.${i.why}` as never) : t(!app.live ? 'sapp.health.wait.past' : app.computing ? 'sapp.health.wait.computing' : 'sapp.health.wait')]);
    }
    const here: Item[] = i.items.map((x) => ({ name: x.host || x.id, ok: true }));
    if (!here.length) return check('instances', 'bad', [{ name: '', ok: false, gone: true }], [t('sapp.health.noneRuns')]);
    const left = app.findings?.find((f) => f.code === 'instances_left');
    if (!left) return check('instances', 'ok', here, [of_(here.length, here.length)]);
    const before = left.before ?? i.before.count;
    const gone = left.count ?? Math.max(1, before - here.length);
    const items = [...Array.from({ length: gone }, () => ({ name: '', ok: false, gone: true })), ...here];
    const since = left.since ? t('sapp.health.since', { time: when(left.since / 1000, viewAt(app)) }) : of_(here.length, before);
    return check('instances', 'warn', items, [t('sapp.health.fewer', { n: gone }), since]);
  };

  // Read now and computed, the checks are missing only for an application known by the names of its topics.
  const why = t(app.computing ? 'sapp.health.wait.computing' : !app.live ? 'sapp.health.wait.past' : 'sapp.health.wait.named');
  // Without a repartition topic there is nothing to purge nor to share: one tile says so.
  const middle = !reps.length && !app.computing
    ? [check('repartition', 'ok', [], [t('sapp.health.noRepartition'), t('sapp.health.noRepartition.more')])]
    : [purge(), reader()];
  return { checks: [copies(), compaction(), ...middle, instances()], why };
}

/** The widths of tiles in a row of `total`: equal, except that a tile whose words need more takes it from the others. */
export function shares(needs: number[], total: number): number[] {
  const sum = needs.reduce((a, b) => a + b, 0);
  if (sum >= total) return needs.map((n) => (n * total) / sum);
  // The level that fills the row: the tiles that need less than it all get it.
  const sorted = [...needs].sort((a, b) => b - a);
  let rest = total, left = needs.length;
  for (const n of sorted) {
    if (n <= rest / left) break;
    rest -= n;
    left--;
  }
  return needs.map((n) => Math.max(n, rest / left));
}
