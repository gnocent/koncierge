// What the list of the Streams applications says of each one: their order, the words of what is wrong and the filter. The server judges,
// nothing is judged here. Pure: the words are given, no Svelte, no DOM, no clock.
import type { StreamFinding, StreamItem } from '../../lib/api/ecosystem';
import { keepsUp } from '../../lib/groupFacts.ts';
import { hour, kilo, per, span, when } from '../../lib/groupSay.ts';
import type { t, tn } from '../../lib/i18n';

export interface Words { t: typeof t; tn: typeof tn }
/** A finding in words: `short` for a narrow screen. */
export interface Wrong { level: 'bad' | 'warn'; text: string; short: string }

/** An answer without findings has none to show: the head of the screen says it was not judged. */
export const findingsOf = (a: StreamItem) => a.findings ?? [];

/** Its departures are judged: its findings, its instances and the count of before. */
export const departures = (a: StreamItem) => !!a.findings && !!a.instances?.known && a.instances.before.state !== 'unknown';

const judged = (a: StreamItem) => !!a.findings && !!a.checks && departures(a) && a.behind_judged !== false && (a.behind_ms != null || (a.lag_known && a.lag === 0));

/** What may be said of applications with no words of their own: « nothing to report », green, is for `clean` alone. */
export function quiet(apps: StreamItem[], stale: boolean): 'found' | 'unjudged' | 'stale' | 'clean' {
  if (apps.some((a) => findingsOf(a).length)) return 'found';
  if (!apps.every(judged)) return 'unjudged';
  return stale ? 'stale' : 'clean';
}

/** Why the size of the state is not known, in words; nothing when it is, or when the server does not say. */
export const keptWhy = (a: StreamItem, { t }: Words) => (a.kept_total == null && a.kept_total_why ? t(`streams.why.${a.kept_total_why}` as Parameters<Words['t']>[0]) : undefined);

/** Stopped before everything, then bad, warn, and nothing found. */
const rank = (a: StreamItem) => (findingsOf(a).some((f) => f.code === 'stopped') ? 0 : findingsOf(a).some((f) => f.level === 'bad') ? 1 : findingsOf(a).length ? 2 : 3);

export const ordered = (items: StreamItem[]): StreamItem[] =>
  [...items].sort((a, b) => rank(a) - rank(b) || (b.behind_ms ?? -1) - (a.behind_ms ?? -1) || a.name.localeCompare(b.name));

/** The name, the topics read and those written; `conf`: certain, probable, or any. */
export function filtered(items: StreamItem[], q: string, conf: string): StreamItem[] {
  const needle = q.toLowerCase();
  const has = (s: string) => s.toLowerCase().includes(needle);
  return items.filter((a) => (!conf || a.confidence === conf) && (!needle || has(a.name) || a.sources.some(has) || a.written.some(has)));
}

function words(f: StreamFinding, a: StreamItem, now: number, { t, tn }: Words): [string, string] {
  switch (f.code) {
    case 'stopped':
      return [f.since ? t('sdraw.wrong.stoppedSince', { time: when(f.since / 1000, now) }) : t('sdraw.wrong.stopped'), t('sdraw.wrong.stopped.short')];
    case 'behind': {
      if (keepsUp(a.read, a.produced) === false) {
        const vars = { read: per(a.read, a.produced), produced: per(a.produced) };
        return [t('sdraw.wrong.slower', vars), t('sdraw.wrong.slower.short', vars)];
      }
      const d = span(f.value === undefined ? null : f.value / 1000);
      return [t('sdraw.wrong.waits', { d }), t('sdraw.wrong.waits.short', { d })];
    }
    case 'rising':
      return [t('sdraw.wrong.rising', { n: f.step ?? 0 }), t('sdraw.wrong.rising.short')];
    case 'one_copy':
      return [tn('sdraw.wrong.oneCopy', f.count ?? 1), tn('sdraw.wrong.oneCopy.short', f.count ?? 1)];
    case 'instances_left': {
      const n = f.count ?? 1;
      const short = tn('sdraw.wrong.left', n);
      if (!f.since) return [short, short];
      const s = f.since / 1000;
      const at = when(s, now);
      return [tn('sdraw.wrong.leftAt', n, { time: at === hour(s) ? t('sdraw.at', { time: at }) : at }), short];
    }
    case 'foreign_reader':
      return [t('sdraw.wrong.foreign', { group: f.group ?? '' }), t('sdraw.wrong.foreign.short')];
    case 'repart_stuck':
      return [t('sdraw.wrong.stuck'), t('sdraw.wrong.stuck.short')];
    case 'not_compacted':
      return [t('sdraw.wrong.raw'), t('sdraw.wrong.raw.short')];
  }
}

/** The bubble of the unread of an application: that they are rising, as the server judges it, or why they are not told; and what its consumer group counts more. */
export const lagBubble = (a: StreamItem, { t, tn }: Words) =>
  [a.lag_rising ? t('slist.lag.rising') : a.lag_known ? undefined : t('streams.lag.unknown.help'), a.lag_known && a.lag_left_out > 0 ? tn('slist.lag.leftOut', a.lag_left_out_topics, { lag: kilo(a.lag_left_out) }) : undefined]
    .filter(Boolean)
    .join(' — ') || undefined;

/** In the order of the server, the gravest first; `now` (seconds) is the date of the view. */
export const wrongs = (a: StreamItem, now: number, w: Words): Wrong[] =>
  findingsOf(a).map((f) => {
    const [text, short] = words(f, a, now, w);
    return { level: f.level, text, short };
  });
