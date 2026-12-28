// The verdict of the page of a Streams application: its first finding, as the server sorts them, or what could not be judged.
// Pure: the words are given, no Svelte, no DOM, no clock.
import type { Verdict } from '../../components/frame/Indicators.svelte';
import type { StreamApp, StreamFinding } from '../../lib/api/ecosystem';
import { keepsUp } from '../../lib/groupFacts.ts';
import { per, span, when } from '../../lib/groupSay.ts';
import type { t, tn } from '../../lib/i18n';
import { bare } from '../../lib/streamsDraw.ts';

export interface Words { t: typeof t; tn: typeof tn }

/** The date of the view, in seconds: that of the server when live. */
export const viewAt = (app: StreamApp) => (app.live ? (app.now_ms ?? app.at) : app.at) / 1000;

/** When this instance was last in the group (ms), by its own spans: the last drop of the count may be another one's. */
export const leftAt = (app: StreamApp, id: string): number | undefined => app.presence?.instances.find((p) => p.id === id)?.spans?.at(-1)?.to;

/** Since when the start of a repartition has not moved. */
export const still = (since: number | undefined, app: StreamApp, { t }: Words) =>
  since ? t('sapp.detail.still', { time: when(since / 1000, viewAt(app)) }) : t('sapp.detail.still.bare');

/** The store a changelog holds, else what its name says. */
const storeOf = (app: StreamApp, topic: string, t: Words['t']) => app.stores.find((s) => s.changelog === topic)?.name ?? bare(topic, app.name, t);

function found(f: StreamFinding, app: StreamApp, { t, tn }: Words): [string, string] {
  const now = viewAt(app);
  const since = f.since ? when(f.since / 1000, now) : '';
  switch (f.code) {
    case 'stopped':
      return [t('sapp.verdict.stopped'), since ? t('sapp.verdict.stopped.since', { time: since }) : t('sapp.verdict.stopped.text')];
    case 'behind': {
      const name = f.step ? t('sapp.verdict.step', { n: f.step }) : t('sapp.verdict.behind');
      const slower = !f.step && keepsUp(app.read, app.produced) === false;
      return [name, slower ? t('sapp.verdict.behind.slower', { read: per(app.read, app.produced), produced: per(app.produced) })
        : t('sapp.verdict.behind.oldest', { d: span(f.value === undefined ? null : f.value / 1000) })];
    }
    case 'rising':
      return [t('sapp.verdict.rising', { n: f.step ?? 0 }), t('sapp.verdict.rising.text')];
    case 'one_copy':
      return [tn('sapp.verdict.oneCopy', f.count ?? 1), storeOf(app, f.topic ?? '', t)];
    case 'not_compacted':
      return [t('sapp.verdict.raw'), storeOf(app, f.topic ?? '', t)];
    case 'instances_left':
      return [tn('sapp.verdict.left', f.count ?? 1), since ? t('sapp.verdict.left.since', { time: since }) : t('sapp.verdict.left.of', { now: app.instances?.items?.length ?? 0, before: f.before ?? 0 })];
    case 'foreign_reader':
      return [t('sapp.verdict.foreign'), f.group ?? ''];
    case 'repart_stuck':
      return [t('sapp.verdict.stuck'), bare(f.topic ?? '', app.name, t)];
  }
}

/** What a finding could not be looked for in: « all is well » is said only when this is empty. */
function unjudged(app: StreamApp, { t }: Words): string[] {
  if (app.computing) return [t('sapp.unjudged.computing')];
  const out: string[] = app.findings ? [] : [t('sapp.unjudged.findings')];
  if (app.behind_ms == null && !(app.lag_known && app.lag === 0)) out.push(t('sapp.unjudged.lag'));
  if (!app.checks) out.push(t('sapp.unjudged.checks'));
  if (!app.instances?.known) out.push(t('sapp.unjudged.instances'));
  else if (app.instances.before.state === 'unknown') out.push(t('sapp.unjudged.left'));
  return out;
}

/** `stale`: the reading or its pass is old, nothing is said green. */
export function verdict(app: StreamApp, stale: boolean, words: Words): Verdict {
  const { t } = words;
  const first = app.findings?.[0];
  if (first) {
    const [nom, texte] = found(first, app, words);
    return { niveau: first.level, nom, texte };
  }
  const missing = unjudged(app, words);
  return {
    // What is not judged is not said to be well: grey.
    niveau: stale || app.computing || !app.findings || missing.length ? 'mute' : 'ok',
    nom: t(missing.length ? 'sapp.verdict.nothingSeen' : 'sapp.verdict.well'),
    texte: missing.length ? t('sapp.verdict.unjudged', { what: missing.join(', ') }) : t('sapp.verdict.nothing'),
  };
}

/** The brokers that hold a store: « broker 3 » when it is one, whose loss loses the state; their count above, and their numbers in the bubble. */
export function spread(ids: number[], { t, tn }: Words): { value: string; title?: string } {
  return ids.length === 1
    ? { value: t('sapp.detail.brokerIs', { id: ids[0] }) }
    : { value: tn('sapp.detail.brokers', ids.length), title: t('sapp.detail.brokerList', { list: ids.join(', ') }) };
}
