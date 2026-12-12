// « D'où vient l'écart ? » (the flow of a group): what upstream of it differs from its usual at the same hour, in words that say a
// coincidence in time, never a cause. The figures come from the server (`upstream`), by the one rule shared with the lag of a group.
import type { Flow, FlowUpstream, UsualFigure } from './api';
import { rate } from './format';
import { t, tn } from './i18n';
import { prefs } from './prefs.svelte';

/** A ratio to its usual, to two digits at most: « 0,68 », « 1,54 ». */
export const ratioWords = (v: number): string => v.toLocaleString(prefs.lang === 'fr' ? 'fr-FR' : 'en-GB', { maximumFractionDigits: 2 });

/** The topics of a group's entry that the flow draws, by node id: they are lit, each with its ratio. */
export function gapNodes(up: FlowUpstream | undefined): Map<string, number> {
  return new Map((up?.topics ?? []).filter((x) => x.drawn).map((x) => [`t:${x.name}`, x.burst]));
}

/** The line that says how the group reads against its usual, or that it reads as usual (then the topics are what is told). */
export function slowWords(up: FlowUpstream): string | null {
  return up.is_slow && up.read !== undefined && up.usual !== undefined ? t('flow.gap.slow', { x: ratioWords(up.slow ?? 0), read: rate(up.read), usual: rate(up.usual) }) : null;
}

/** One topic of the list: its ratio, what it produces and what it usually does, and, when the flow does not draw it, why not. `others` is how many topics the fold of the column holds. */
export function topicWords(x: NonNullable<FlowUpstream['topics']>[number], others = 0): string {
  const why = x.drawn ? '' : ` · ${x.why ? t(`flow.gap.why.${x.why}`, { others: t('flow.othersTopics', { n: others }) }) : t('flow.gap.notDrawn')}`;
  return t('flow.gap.topic', { name: x.name, x: ratioWords(x.burst), now: rate(x.now), usual: rate(x.usual) }) + why;
}

/** What closes the list: the topics looked at that stay under the threshold, and how many were looked at when not all are named. */
export function lookedWords(up: FlowUpstream): string {
  const below = up.below ?? [];
  const named = (up.topics?.length ?? 0) + below.length;
  const parts: string[] = [];
  if (below.length) parts.push(t('flow.gap.below', { list: below.map((b) => t('flow.gap.belowOne', { name: b.name, x: ratioWords(b.ratio) })).join(', ') }));
  if ((up.looked ?? 0) > named) parts.push(tn('flow.gap.looked', up.looked ?? 0));
  parts.push(t('flow.gap.coincidence'));
  return parts.join(' ');
}

/** Why a group has no usual yet: the series is young, or too few days have measures at this hour. Null when it has one. */
export function noUsualWords(u: UsualFigure | undefined): string | null {
  if (!u || u.value !== undefined) return null;
  if (u.reason === 'short_history') return t('flow.gap.noUsual.short', { days: u.age_days ?? 0 });
  if (u.reason === 'few_days') return t('flow.gap.noUsual.few', { days: u.days });
  return null;
}

/** Whether the gaps upstream are told: only live, and never in a comparison. Else, why not. */
export function gapOff(flow: Flow): string | null {
  // A comparison is told first: its flow is a past one too, but « past date » would not be the reason the person sees.
  if (flow.compare && !flow.compare.none) return t('flow.gap.off.compare');
  if (!flow.live) return t('flow.gap.off.past');
  return null;
}
