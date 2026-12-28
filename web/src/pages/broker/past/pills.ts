// What a change of a broker is in a few words, and the pills of the first line. Pure: the words are given, no Svelte, no DOM, no clock.
import type { FriezePill, FriezeTone } from '../../../components/group/draw/frieze.types';
import type { BrokerChange, ChangeKind } from '../../../lib/api/health';
import { count, span } from '../../../lib/groupSay.ts';
import type { t, tn } from '../../../lib/i18n';
import type { Picto } from '../../../lib/pictos';
import { DISK_BAD } from '../../../lib/limits.ts';
import type { Type } from './address.ts';

export interface Words { t: typeof t; tn: typeof tn }

export const TYPE_OF: Record<ChangeKind, Type> = { stop: 'stop', joined: 'stop', config: 'config', moved: 'moved', isr: 'isr', dirs: 'disk', disk: 'disk' };
/** The band that a change moves. */
export const BAND_OF: Record<ChangeKind, string> = { stop: 'leaders', joined: 'leaders', config: 'kafka', moved: 'disk', isr: 'leaders', dirs: 'disk', disk: 'disk' };

export const percent = (v: number): string => `${Math.round(v * 100)} %`;

export interface Said { icon: Picto; words: string; short: string; tone?: FriezeTone }

export function changeSay(c: BrokerChange, { t, tn }: Words): Said {
  switch (c.kind) {
    case 'stop': {
      if (c.to === undefined) return { icon: 'caution', words: t('bpast.change.lost'), short: t('bpast.short.stop'), tone: 'bad' };
      const d = span((c.down_ms ?? c.to - c.from) / 1000);
      return { icon: 'replay', words: t('bpast.change.stopped', { d }), short: d };
    }
    case 'joined':
      return { icon: 'replay', words: t('bpast.change.joined'), short: t('bpast.short.joined') };
    case 'config': {
      const lines = c.lines ?? [];
      const words = lines.length === 1 ? t('bpast.change.setting', { key: lines[0].key, value: lines[0].new ?? t('bpast.change.unset') }) : tn('bpast.change.settings', lines.length);
      return { icon: 'configuration', words, short: t('bpast.short.config') };
    }
    case 'moved': {
      const got = c.received ?? 0;
      const n = got || (c.given ?? 0);
      return { icon: 'copies', words: tn(got ? 'bpast.change.received' : 'bpast.change.given', n, { n: count(n) }), short: count(n) };
    }
    case 'isr': {
      const n = c.partitions_max;
      return { icon: 'caution', words: n === undefined ? t('bpast.change.isrSome') : tn('bpast.change.isr', n, { n: count(n) }), short: n === undefined ? 'ISR' : count(n), tone: c.to === undefined ? 'warn' : undefined };
    }
    case 'dirs':
      return { icon: 'disk', words: t(c.offline ? 'bpast.change.dirOffline' : 'bpast.change.dirs'), short: t('bpast.short.dirs'), tone: c.offline ? 'bad' : undefined };
    case 'disk': {
      const p = percent(c.limit ?? 0);
      return { icon: 'disk', words: t('bpast.change.disk', { p }), short: p, tone: (c.limit ?? 0) >= DISK_BAD ? 'bad' : 'warn' };
    }
  }
}

/** What lasted is drawn down to its end (`end` for what still goes on); the types filtered out are shut. */
export function pillsOf(changes: readonly BrokerChange[], show: readonly Type[], end: number, words: Words): FriezePill[] {
  return changes.map((c): FriezePill => {
    const lasts = c.kind === 'stop' || c.kind === 'isr' || c.kind === 'moved';
    return { id: c.id, from: c.from, to: lasts ? (c.to ?? end) : undefined, shut: !show.includes(TYPE_OF[c.kind]), ...changeSay(c, words) };
  });
}
