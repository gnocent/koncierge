// The verdict, the figures and the pill at the head of the Flow screen. Pure: the words are given, no Svelte, no DOM, no clock.
// The readings are those counted by the server (`reads`); a figure that is not known is a dash with its reason, never 0. The address
// each figure leads to is that of the component.
import type { Indicateur, Verdict } from '../../components/frame/Indicators.svelte';
import type { Flow, FlowNode } from '../../lib/api/flow';
import type { Etat } from '../../lib/frame.svelte';
import { flowFigures } from '../../lib/flowSummary.ts';
import { allRead, floorRate, issuesOf } from './issues.ts';
import { count, DASH, kilo, list, per } from '../../lib/groupSay.ts';
import type { t, tn } from '../../lib/i18n';

export interface Words { t: typeof t; tn: typeof tn }
export type TopItem = Omit<Indicateur, 'href' | 'testid'> & { testid: string };

interface Input {
  flow: Flow;
  /** The collection is silent: the current rates are not known. */
  mute: boolean;
  /** A search or a filter changes the figures. */
  filtered: boolean;
  /** Only the topics nobody reads are drawn: nothing is told of the readings. */
  unreadOnly?: boolean;
  /** The short words, when the long ones do not fit the line. */
  narrow: boolean;
  /** The late consumer groups the sentence names before it counts the others. */
  named?: number;
  words: Words;
}

/**
 * The verdict of a screen reduced to brokers, whose figures are those of the flow without that reduction: « across the cluster » only
 * when nothing else narrows them, else what they count.
 */
export function headOf(verdict: Verdict, { reduced, zoom, filtered, words: { t } }: { reduced: boolean; zoom: Record<string, string | undefined> | null; filtered: boolean; words: Words }): Verdict {
  if (!reduced) return verdict;
  const names = Object.entries(zoom ?? {}).flatMap(([k, v]) => (k !== 'broker' && v ? [v] : []));
  if (!names.length && !filtered) return { ...verdict, texte: t('again.cluster'), bulle: verdict.texte };
  return { ...verdict, texte: [verdict.texte, [names.join(' · '), t('again.allBrokers')].filter(Boolean).join(' ')].filter(Boolean).join(' · ') };
}

/** `rate_partial`: a sum that lacks a rate, so a floor. */
const partial = (nodes: FlowNode[]) => nodes.some((n) => (n as FlowNode & { rate_partial?: boolean }).rate_partial);
const NAMED = 3;

export function topline({ flow, mute, filtered, unreadOnly, narrow, named = NAMED, words }: Input): { verdict: Verdict; items: TopItem[]; etat?: Pick<Etat, 'niveau' | 'texte'> } {
  const { t, tn } = words;
  const said = (texte: string) => (filtered ? [texte, t('flowp.top.filtered')].filter(Boolean).join(' · ') : texte);
  const topics = flow.scope?.length ? flow.scope : (flow.topics ?? []);
  const groups = flow.groups ?? [];
  if (!topics.length && !groups.length) return { verdict: { niveau: 'note', nom: t('flowp.state.empty'), texte: said('') }, items: [] };

  const f = flowFigures(flow);
  const issues = issuesOf(flow, mute);
  const { total, late, bad, unjudged, stopped } = issues;
  const tile = (id: string, valeur: string | null, libelle: string, more: Partial<TopItem> = {}, why?: string): TopItem => ({
    id, testid: `flow-band-${id}`, libelle,
    valeur: valeur ?? DASH,
    ...more,
    ...(valeur === null ? { indisponible: true, bulle: why, niveau: undefined } : {}),
  });
  const rate = (v: number, floor: boolean) => (mute ? null : floorRate(v, floor, (x) => t('flowp.top.rate', { v: x >= 1e4 ? kilo(x) : per(x) })));

  const producers = f.producers.n;
  const producedBy = !narrow && flow.groups_by !== 'family' && producers > 0;
  // A producer that was not counted makes the number a floor.
  const made = `${f.producers.approx ? '≥ ' : ''}${count(producers)}`;
  // Said in a bubble: what the scope holds, when every node says it.
  const held = (nodes: FlowNode[], of: 'members' | 'partitions') => (nodes.length && nodes.every((n) => n[of] !== undefined) ? nodes.reduce((a, n) => a + n[of]!, 0) : null);
  const partitions = held(topics, 'partitions');
  const members = held(groups, 'members');
  const producedHelp = [producedBy ? tn('flowp.top.producedHelp', producers, { n: count(producers) }) : '', partitions === null ? '' : tn('flowp.top.partitions', partitions, { n: count(partitions) })].filter(Boolean).join(' ');
  const items = [
    tile('produced', rate(f.produced.rate, partial(topics)), producedBy ? tn('flowp.top.producedBy', producers, { n: made }) : t('flowp.top.produced'),
      producedHelp ? { bulle: producedHelp } : {}, t(mute ? 'flowp.top.muteWhy' : 'flowp.top.rateUnknown')),
    ...(unreadOnly ? [] : [tile('read', rate(f.read.rate, partial(groups)), narrow || flow.groups_total === undefined ? t('flowp.top.read') : tn('flowp.top.readBy', flow.groups_total, { n: count(flow.groups_total) }),
      members === null ? {} : { bulle: tn('flowp.top.members', members, { n: count(members) }) }, t(mute ? 'flowp.top.muteWhy' : 'flowp.top.rateUnknown'))]),
    tile('unread', issues.unread === null ? null : tn('flowp.top.topics', issues.unread, { n: count(issues.unread) }),
      narrow ? t('flowp.top.noReader') : t('flowp.top.noReaderOf', { total: count(f.topics.total) }), {}, t('flowp.top.noReaderUnknown')),
  ];
  if (stopped) items.push(tile('stopped', tn('flowp.top.groups', stopped, { n: count(stopped) }), tn('flowp.top.stopped', stopped), { niveau: 'warn' }));

  if (unreadOnly) {
    const nom = issues.unread === null ? t('flowp.top.noReader') : `${tn('flowp.top.topics', issues.unread, { n: count(issues.unread) })} ${t('flowp.top.noReader')}`;
    return { verdict: { niveau: 'note', nom, texte: said('') }, items, ...(mute ? { etat: { niveau: 'mute' as const, texte: t('flowp.pill.mute') } } : {}) };
  }
  const tone = mute ? 'mute' : bad ? 'bad' : late ? 'warn' : unjudged ? 'mute' : stopped ? 'warn' : 'ok';
  const pill = mute ? t('flowp.pill.mute')
    : late ? tn('flowp.pill.late', late)
    : unjudged ? tn('flowp.pill.unjudged', unjudged, { n: count(unjudged) })
    : stopped ? `${tn('flowp.top.groups', stopped, { n: count(stopped) })} ${tn('flowp.top.stopped', stopped)}`
    : !total ? t('flowp.top.noRead')
    : t(allRead(issues) ? 'flowp.pill.ok' : 'flowp.top.noneLate');
  const etat = { niveau: tone, texte: pill } as const;
  const last = mute ? t('flowp.top.atLast') : '';

  if (!late) {
    const nom = !total && !unjudged ? t('flowp.top.noRead') : !allRead(issues) ? t('flowp.top.noneLate') : narrow ? t('flowp.pill.ok') : t('flowp.top.allRead');
    const texte = [total ? tn('flowp.top.upToDate', total, { n: count(total) }) : '', unjudged ? tn('flowp.top.unjudged', unjudged, { n: count(unjudged) }) : '', last].filter(Boolean).join(' · ');
    return { verdict: { niveau: total || unjudged || mute ? tone : 'note', nom, texte: said(texte) }, items, etat };
  }

  const names = groups
    .filter((g) => g.trouble > 0 && g.kind === 'group')
    .sort((a, b) => (b.bad ?? 0) - (a.bad ?? 0) || (b.behind?.age ?? 0) - (a.behind?.age ?? 0))
    .map((g) => g.name);
  const texte = flow.groups_by === 'family' ? t('flowp.top.oneReading')
    : flow.level === 'family' ? t('flowp.top.inFamily', { name: flow.name ?? '' })
    : !names.length ? ''
    : narrow ? tn('flowp.top.lateGroups', names.length, { n: count(names.length) })
    : names.length > named ? `${names.slice(0, named).join(', ')} +${names.length - named}` : list(names);
  const nom = narrow ? t('flowp.top.lateShort', { n: count(late), total: count(total) }) : tn('flowp.top.late', late, { n: count(late), total: count(total) });
  return { verdict: { niveau: tone, nom, texte: said([texte, last].filter(Boolean).join(' · ')) }, items, etat };
}
