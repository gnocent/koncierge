// The answer and the figures at the head of the Description tab of a topic. Pure: the words are given. A figure that is not known is a
// dash with its reason, never 0.
import type { Indicateur, Verdict } from '../../../components/frame/Indicators.svelte';
import type { TopicDetail } from '../../../lib/api/topics';
import { bytes, duration } from '../../../lib/format.ts';
import { DASH } from '../../../lib/groupSay.ts';
import { settled } from './facts.ts';
import type { t, tn } from '../../../lib/i18n';

export interface Words { t: typeof t; tn: typeof tn }
export type TopItem = Omit<Indicateur, 'href'>;

export function topline({ detail, producers, readers, brokers, config, own, at, narrow, words: { t, tn } }: {
  detail: TopicDetail;
  /** null: not counted. */
  producers: number | null;
  /** null: not read. */
  readers: { stopped?: boolean }[] | null;
  /** The brokers of the cluster; null: not read. */
  brokers: number | null;
  /** By key, the values of the configuration; null: not read. */
  config: Record<string, string> | null;
  /** The keys set on the topic itself. */
  own?: Set<string>;
  /** The date of the view; undefined: live. */
  at?: number;
  narrow: boolean;
  words: Words;
}): { verdict: Verdict; items: TopItem[] } {
  const s = detail.summary;
  const parts = detail.partitions ?? [];
  const past = at !== undefined;
  const tile = (id: string, valeur: string | null, libelle: string, more: Partial<TopItem> = {}): TopItem => ({
    id, testid: `topic-about-${id}`, libelle, valeur: valeur ?? DASH, ...more, ...(valeur === null ? { indisponible: true } : {}),
  });
  /** « ≠ default » in the bubble of the figure that a setting of the topic itself feeds. */
  const set = (...keys: string[]): Partial<TopItem> => (keys.some((k) => own?.has(k)) ? { bulle: t('desc.set.diff') } : {});
  const live = (id: string) => tile(id, null, t('tabout.top.live'), { bulle: t('tabout.top.live') });

  // What can fall: the smallest ISR of a partition, the replicas being added left aside, less what is demanded.
  const copies = (): TopItem => {
    const min = s.min_isr;
    const replication = parts.length ? Math.max(...parts.map((p) => settled(p).length)) : s.replication;
    const fall = !min || !parts.length ? null : Math.max(0, Math.min(...parts.map((p) => settled(p).filter((b) => p.isr.includes(b)).length)) - min);
    const can = fall === null ? t('tabout.top.fallUnknown') : fall ? tn('tabout.top.fall', fall) : t('tabout.top.noFall');
    const said = !min ? null : narrow ? tn('tabout.top.copiesShort', min, { replication }) : `${tn('tabout.top.copies', replication)}, ${tn('tabout.top.demanded', min)}`;
    return tile('copies', said, narrow && min ? t('tabout.top.required') : can, set('min.insync.replicas'));
  };
  const kept = (): TopItem => {
    if (past) return live('retention');
    // A configuration that was not read leaves the verdict of the retention empty: only `/config` then tells.
    const verdict = detail.retention?.unknown?.no_config ? undefined : detail.retention;
    const value = (key: string) => Number(config?.[key] ?? NaN);
    const ms = verdict?.set_ms ?? value('retention.ms');
    const size = verdict?.set_bytes ?? value('retention.bytes');
    if (s.compacted) {
      const policy = config?.['cleanup.policy'] ?? detail.config?.['cleanup.policy'];
      const also = policy === undefined ? t('tabout.top.retention')
        : !policy.includes('delete') ? t(narrow ? 'tabout.top.onePerKey' : 'tabout.top.lastOfKey')
          : Number.isNaN(ms) ? t('tabout.top.thenUnknown') : ms < 0 ? t('tabout.top.thenNever') : t('tabout.top.thenErased', { d: duration(ms) });
      return tile('retention', t('tabout.top.compacted'), also, set('cleanup.policy'));
    }
    const limit = Number.isNaN(size) ? t('tabout.top.sizeUnknown') : size > 0 ? t('tabout.top.sizeAtMost', { size: bytes(size) }) : t('tabout.top.noSize');
    if (Number.isNaN(ms)) return tile('retention', null, t('tabout.top.retention'));
    return tile('retention', ms < 0 ? t('tabout.top.forever') : t('tabout.top.kept', { d: duration(ms) }), limit, set('retention.ms', 'retention.bytes', 'cleanup.policy'));
  };
  // One partition without its size and the total is not known.
  const size = (): TopItem => {
    if (past) return live('size');
    const known = parts.length > 0 && parts.every((p) => p.size !== undefined);
    return tile('size', known ? bytes(parts.reduce((a, p) => a + p.size!, 0)) : null, t('tabout.top.copiesIncluded'));
  };
  const message = (): TopItem => {
    if (past) return live('message');
    const max = config?.['max.message.bytes'];
    return tile('message', max === undefined ? null : t('tabout.top.atMost', { size: bytes(Number(max)) }), t('tabout.top.perMessage'), set('max.message.bytes'));
  };
  const team = tile('team', s.team ?? t('tabout.top.noTeam'), t(narrow ? 'tabout.top.teamShort' : 'tabout.top.team'), { testid: 'topic-team' });

  const on = s.brokers?.length ?? new Set(parts.flatMap((p) => p.replicas)).size;
  const laid = `${tn('tabout.top.partitions', s.partitions)}, ${brokers === null ? tn('tabout.top.brokers', on) : tn('tabout.top.brokersOf', brokers, { on })}`;
  const stopped = !!readers?.length && readers.every((r) => r.stopped);
  const made = producers === null ? t('tabout.top.producersUnknown') : tn('tabout.top.producers', producers);
  const read = readers === null ? t('tabout.top.readersUnknown') : readers.length ? tn('tabout.top.readers', readers.length) : t('tabout.top.noReader');
  const verdict: Verdict = s.offline ? { niveau: 'bad', nom: tn('tabout.top.offline', s.offline), texte: laid } : stopped ? { niveau: 'bad', nom: tn('tabout.top.stopped', readers!.length), texte: laid } : { niveau: 'note', nom: `${made}, ${read}`, texte: laid };
  return { verdict, items: [copies(), kept(), size(), message(), team] };
}
