// The answer and the four figures at the head of the rules of a cluster: the first case that applies. Pure: the words are given, no Svelte,
// no DOM, no clock. A figure that is not known is a dash with its reason, never 0.
import type { Indicateur, Verdict } from '../../../components/frame/Indicators.svelte';
import type { ClusterEventRule, ClusterRule, ClusterRulesView, RuleStateName } from '../../../lib/api/alerts.ts';
import type { t, tn } from '../../../lib/i18n';

export interface Words {
  t: typeof t;
  tn: typeof tn;
  /** A date and an hour of a date in ms. */
  day: (ms: number) => string;
  hour: (ms: number) => string;
}
export type TopItem = Omit<Indicateur, 'href' | 'testid'> & { testid: string };
export type Said = { verdict: Verdict; items: TopItem[] };

/** A rule as the head of the screen counts it. */
interface Counted {
  mine: boolean;
  active: boolean;
  state: RuleStateName;
  since?: number;
  ringsAt?: number;
}

const isEvent = (r: ClusterRule | ClusterEventRule): r is ClusterEventRule => r.kind === 'event';

function counted(view: ClusterRulesView): Counted[] {
  const mine = (view.items ?? []).map((r): Counted => {
    const active = r.active !== false;
    // A rule on events has no state: it watches, and never rings here.
    if (isEvent(r)) return { mine: true, active, state: 'calm' };
    const s = r.state_now;
    return { mine: true, active, state: s?.state ?? 'unknown', since: s?.began ?? s?.since, ringsAt: s?.rings_at };
  });
  const shipped = view.shipped.map((r): Counted => ({ mine: false, active: r.active, state: r.state, since: r.since, ringsAt: r.rings_at }));
  const thresholds = view.thresholds.map((r): Counted => ({ mine: false, active: r.active, state: r.state, since: r.state_now?.began ?? r.since, ringsAt: r.state_now?.rings_at }));
  return [...mine, ...shipped, ...thresholds];
}

const watches = (r: Counted) => r.active && (r.state === 'calm' || r.state === 'past' || r.state === 'crossed');
// Active and not judged: nothing says that it is calm.
const blind = (r: Counted) => r.active && (r.state === 'unmeasured' || r.state === 'unknown');
const least = (l: (number | undefined)[]) => {
  const known = l.filter((v): v is number => v !== undefined);
  return known.length ? Math.min(...known) : null;
};

export function topline({ view, words }: { view: ClusterRulesView | null; words: Words }): Said {
  const { t, tn, day, hour } = words;
  const item = (id: string, valeur: string, libelle: string, more: Partial<TopItem> = {}): TopItem => ({ id, testid: `rules-top-${id}`, valeur, libelle, ...more });
  const said = (niveau: Verdict['niveau'], nom: string, texte: string, items: TopItem[]): Said => ({ verdict: { niveau, nom, texte }, items });
  const unread = () => t('rboard.top.unread');
  if (!view) {
    const unknown = (id: string, libelle: string) => item(id, '–', libelle, { indisponible: true, bulle: t('rboard.top.unreadWhy') });
    return said('mute', unread(), t('rboard.top.unreadWhy'), [unknown('mine', t('rboard.top.mineName')), unknown('shipped', t('rboard.top.shippedName')), unknown('muted', t('rboard.top.mutedName')), unknown('channels', t('rboard.top.channelsName'))]);
  }

  const all = counted(view);
  const watching = all.filter(watches);
  const ringing = all.filter((r) => r.active && r.state === 'crossed');
  const past = all.filter((r) => r.active && r.state === 'past');

  const mine = all.filter((r) => r.mine);
  const never = (view.items ?? []).filter((r) => r.active !== false && !isEvent(r) && r.state_now !== undefined && r.state_now.measured_at === undefined).length;
  const mineRinging = mine.filter((r) => r.active && r.state === 'crossed').length;
  const mineBlind = mine.filter(blind).length;
  const mineSays =
    [mineRinging ? tn('rboard.top.ringing', mineRinging) : '', never ? tn('rboard.top.never', never) : '', mineBlind > never ? tn('rboard.top.blind', mineBlind - never) : ''].filter(Boolean).join(', ') ||
    (mine.length ? t('rboard.top.noneRinging') : t('rboard.top.toCreate'));
  const shipped = all.filter((r) => !r.mine);
  const [on, loud] = [shipped.filter(watches).length, shipped.filter((r) => r.active && r.state === 'crossed').length];
  const dark = shipped.filter(blind).length;
  const shippedSays = [tn('rboard.top.watching', on), loud ? tn('rboard.top.ringing', loud) : '', dark ? tn('rboard.top.blind', dark) : ''].filter(Boolean).join(', ');
  const off = shipped.filter((r) => !r.active);
  const hot = off.filter((r) => r.state === 'crossed' || r.state === 'past').length;
  const channelItem = (): TopItem => {
    const l = view.channels;
    if (!l) return item('channels', '–', t('rboard.top.channelsName'), { indisponible: true, bulle: t('rboard.top.channelsUnknown') });
    if (!l.length) return item('channels', t('rboard.top.noChannel'), t('rboard.top.nobody'), { niveau: 'warn' });
    const failing = l.filter((c) => c.failing).length;
    return failing ? item('channels', tn('rboard.top.channels', l.length), tn('rboard.top.failing', failing), { niveau: 'bad' }) : item('channels', tn('rboard.top.channels', l.length), t('rboard.top.noneFailing'));
  };
  const items = [
    item('mine', mine.length ? tn('rboard.top.mine', mine.length) : t('rboard.top.noneMine'), mineSays, never || mineBlind ? { niveau: 'warn' } : {}),
    item('shipped', tn('rboard.top.shipped', shipped.length), shippedSays),
    item('muted', tn('rboard.top.muted', off.length), hot ? tn('rboard.top.hot', hot) : t('rboard.top.cutOrExcluded'), hot ? { niveau: 'warn' } : {}),
    channelItem(),
  ];

  if (view.silent_since !== undefined) return said('mute', t('rboard.top.stale', { d: day(view.silent_since) }), t('rboard.top.staleWhy'), items);
  if (ringing.length) {
    const first = least(ringing.map((r) => r.since));
    const name = tn('rboard.top.rings', ringing.length, { m: watching.length });
    return said('bad', name, first === null ? '' : t('rboard.top.since', { d: day(first) }), items);
  }
  if (past.length) {
    const at = least(past.map((r) => r.ringsAt));
    return said('warn', tn('rboard.top.past', past.length), at === null ? t('rboard.top.notRung') : t('rboard.top.ringsAt', { h: hour(at) }), items);
  }
  const unjudged = all.filter(blind).length;
  if (watching.length && unjudged) return said('mute', tn('rboard.top.blindRules', unjudged), tn('rboard.top.watch', watching.length), items);
  if (watching.length) return said('ok', t('rboard.top.calm'), tn('rboard.top.watch', watching.length), items);
  // Nothing judged is not a calm: either no pass has read the cluster, or nothing here is judged.
  const read = all.some((r) => r.active && r.state !== 'unknown');
  return said('mute', read ? t('rboard.top.idle') : unread(), read ? t('rboard.top.idleWhy') : t('rboard.top.unreadWhy'), items);
}

/** The one thing to do about the rules; `channel`: a link to add one goes with it. */
export type Todo = { text: string; channel?: boolean; /** The object the sentence advises, set apart on the screen. */ name?: string };

const WEEK = 7 * 86_400_000;
/** How often a rule would have sounded in the last 7 days of its replay. */
const rang = (r: ClusterRule) => {
  const to = r.replay?.to;
  return to === undefined ? 0 : (r.replay?.episodes ?? []).filter((e) => e.start > to - WEEK).length;
};

/** The first case that applies; `null` when nothing was judged. `name`: what a shipped rule is called. */
export function todo({ view, words, name }: { view: ClusterRulesView; words: Words; name: (kind: string) => string }): Todo | null {
  const { t, tn } = words;
  const failing = view.channels?.find((c) => c.failing);
  if (failing) return { text: t('rboard.todo.channel', { x: failing.channel }), name: failing.channel };
  const mine = (view.items ?? []).filter((r): r is ClusterRule => r.active !== false && !isEvent(r));
  // Only a missing agent calls for one: a rule not read yet says nothing about its agent.
  const never = mine.find((r) => r.state_now?.why === 'no_agent' && r.state_now.measured_at === undefined);
  if (never) return { text: t('rboard.todo.never', { x: never.name }), name: never.name };
  const all = counted(view);
  const ringing = all.filter((r) => r.active && r.state === 'crossed').length;
  if (ringing && view.channels?.length === 0) return { text: tn('rboard.todo.nobody', ringing), channel: true };
  const noisy = mine.find((r) => rang(r) > 5);
  if (noisy) return { text: t('rboard.todo.noisy', { x: noisy.name, n: rang(noisy) }), name: noisy.name };
  const shipped = [...view.shipped.map((r) => ({ ...r, id: r.kind })), ...view.thresholds.map((r) => ({ ...r, id: r.name }))];
  const muted = shipped.find((r) => !r.active && (r.state === 'crossed' || r.state === 'past'));
  if (muted) return { text: t('rboard.todo.muted', { x: name(muted.id) }), name: name(muted.id) };
  const open = (state: RuleStateName) => mine.find((r) => r.state_now?.state === state)?.name ?? shipped.filter((r) => r.active && r.state === state).map((r) => name(r.id))[0];
  const first = open('crossed') ?? open('past');
  if (first !== undefined) return { text: t('rboard.todo.open', { x: first }), name: first };
  const noObject = mine.find((r) => r.state_now?.why === 'no_object');
  if (noObject) return { text: t('rboard.todo.noObject', { x: noObject.name }), name: noObject.name };
  if (!all.some(watches)) return null;
  const unjudged = all.filter(blind).length;
  return { text: unjudged ? tn('rboard.todo.blind', unjudged) : t('rboard.todo.none') };
}
