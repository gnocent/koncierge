// « Que faire ? » of the Partitions tab of a topic: only what is its own, the advice of the topic being the server's (lib/objectAdvice.ts).
// Pure: the words are given, no Svelte, no DOM.
import type { ActionBody } from '../../../lib/api/actions';
import { list } from '../../../lib/groupSay.ts';
import type { PartsFacts } from './facts.ts';
import type { Words } from './top.ts';

export type Gesture = { kind: 'link'; to: 'koncierge' | 'moves' };

/** « Move it » of a partition: that one alone, never the whole topic. */
export const moveOf = (topic: string, partition: number): ActionBody => ({ kind: 'placement.move', topic, only: [partition] });

/** The rebalance of this topic alone, offered under the drawing when its shares, the rule of the racks or their number call for it. */
export function rebalanceOf(facts: PartsFacts, topic: string): ActionBody | null {
  if (facts.off.length || !(facts.unbalanced || facts.broken.length || facts.one.length)) return null;
  return { kind: 'placement.rebalance', within: { topics: [topic] } };
}

export interface Advice {
  texte: string;
  gesture?: Gesture;
}

export function advice({ facts, stale, words }: { facts: PartsFacts; stale?: number; words: Words }): Advice[] {
  const { t, tn } = words;
  if (stale !== undefined) return [{ texte: t('tparts.advice.unreachable'), gesture: { kind: 'link', to: 'koncierge' } }];
  const { off, behind, moving, partitions } = facts;
  if (moving.length) {
    const arriving = moving.flatMap((p) => p.adding ?? []);
    const ids = [...new Set(arriving)].sort((a, b) => a - b);
    const brokers = ids.length === 1 ? t('tparts.top.broker', { id: ids[0] }) : t('tparts.top.brokerList', { ids: list(ids.map(String)) });
    return [{ texte: tn('tparts.advice.moving', arriving.length, { brokers }), gesture: { kind: 'link', to: 'moves' } }];
  }
  return partitions.length === 1 && !off.length && !behind.length ? [{ texte: t('tparts.advice.single') }] : [];
}
