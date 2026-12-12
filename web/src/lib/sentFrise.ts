// The layout of the frise « Envoyés » (figure 10 of the mock-up J1a), outside any component: which lines, where each send stands on the time,
// which sends touch and make a stack. The drawing only follows what this gives.
import type { AlertEpisode, MessageRecipient, MessageSent } from './api';

export type Span = '24h' | '7d' | '30d';
export const SPANS: Record<Span, number> = { '24h': 86_400_000, '7d': 7 * 86_400_000, '30d': 30 * 86_400_000 };
/** The lines shown at first (the most recently served); the others are folded under a link. */
export const SHOWN = 3;

/** The drawing, in the units of its viewBox: the labels on the left, the time on the right. */
export const X0 = 190;
export const X1 = 974;
/** Two marks closer than this (units) touch: they make a stack. */
export const TOUCH = 26;

/** The place of a moment on the line of time, clamped to the period. */
export function xOf(at: number, from: number, to: number): number {
  const f = Math.min(1, Math.max(0, (at - from) / (to - from)));
  return X0 + f * (X1 - X0);
}

/** The channels a send went to: a free mail with none keeps one empty line. */
export const channelsOf = (m: MessageSent): string[] => (m.channels.length ? m.channels : ['']);

export interface Row {
  channel: string;
  sends: MessageSent[];
  last: number;
}

/** One line per channel (team or alerts), the one served last first; a send to two channels stands on both. */
export function rowsOf(sends: MessageSent[]): Row[] {
  const by = new Map<string, Row>();
  for (const m of sends) {
    for (const ch of channelsOf(m)) {
      const r = by.get(ch) ?? { channel: ch, sends: [], last: 0 };
      r.sends.push(m);
      r.last = Math.max(r.last, m.at);
      by.set(ch, r);
    }
  }
  return [...by.values()].sort((a, b) => b.last - a.last || a.channel.localeCompare(b.channel));
}

export interface Mark {
  x: number;
  sends: MessageSent[];
}

/** The marks of a line: sends that touch (by their place, not their number) are one stack. */
export function marksOf(row: Row, from: number, to: number): Mark[] {
  const marks: Mark[] = [];
  for (const m of [...row.sends].sort((a, b) => a.at - b.at)) {
    const x = xOf(m.at, from, to);
    const prev = marks[marks.length - 1];
    if (prev && x - prev.x < TOUCH) {
      prev.sends.push(m);
      prev.x = (prev.x * (prev.sends.length - 1) + x) / prev.sends.length;
    } else marks.push({ x, sends: [m] });
  }
  return marks;
}

/** The state a stack shows: the one to look at first (a failure over an unknown fate over a send in progress over a delivery). */
export function stateOf(sends: MessageSent[]): MessageSent['state'] {
  for (const s of ['failed', 'unknown', 'sending'] as const) if (sends.some((m) => m.state === s)) return s;
  return 'sent';
}

/** The ticks of the time: every day (7 days), every five days (30 days) or every 3 hours (24 h), at the local midnight or hour; `offset` is the zone's. */
export function ticksOf(from: number, to: number, span: Span, offset: (ms: number) => number): number[] {
  // Thirty days in one drawing: a tick every five days, so that the date written at each one (about 31 units) does not touch the next.
  const step = span === '24h' ? 3 * 3_600_000 : span === '30d' ? 5 * 86_400_000 : 86_400_000;
  const out: number[] = [];
  // Aligned on the zone's own clock: the offset of the moment is added, the step counted, and taken off again.
  let t = Math.ceil((from + offset(from)) / step) * step - offset(from);
  for (; t < to; t += step) out.push(t);
  return out;
}

/** The reasons of a refusal that the screen of the send has words for (`al.reason.*`). */
const REASONS = ['timeout', 'refused', 'dns', 'tls', 'smtp', 'config'];

/** What a failed send came to, in the words of the screen of the send: the refused address, the recipients that changed, or the class of the cause; never the raw word of the server. */
export function failureText(m: Pick<MessageSent, 'reason' | 'refused'>, say: (key: string, vars?: Record<string, string>) => string): string {
  if (m.refused) return `${say('compose.result.failed.title')} ${say('compose.result.refused', { address: m.refused.address })}`;
  if (m.reason === 'changed') return say('compose.result.changed');
  return say('compose.result.failed', { reason: say(`al.reason.${REASONS.includes(m.reason ?? '') ? m.reason : 'other'}`) });
}

/** Whether a send still goes on: the journal is read again until none does. */
export const stillSending = (sends: MessageSent[] | null): boolean => (sends ?? []).some((m) => m.state === 'sending');

/** A name cut to fit its place on the drawing; the whole name stays in a tip. */
export const shorten = (s: string, max: number): string => (Array.from(s).length <= max ? s : `${Array.from(s).slice(0, max - 1).join('')}…`);

/** The alerts worth drawing behind the sends: those a send is about, or that were open (in its clusters) when a send went; the most recent eight. */
export function episodesBehind(episodes: AlertEpisode[], sends: MessageSent[], to: number): AlertEpisode[] {
  const linked = (e: AlertEpisode) =>
    sends.some((m) => m.about.some((a) => a.episode === e.id) || (m.clusters.includes(e.cluster) && m.at >= e.opened && m.at <= (e.closed || to)));
  return episodes.filter(linked).sort((a, b) => b.opened - a.opened).slice(0, 8);
}

export interface Place {
  x: number;
  anchor: 'start' | 'end';
  lane: number;
}
/** Where the names of the alerts are written along the top: one that would leave the drawing is anchored on its right, and one that would touch the one before takes the next lane. */
export function placesOf(xs: number[], chars: number[], right = 996, em = 6.6, lanes = 3): Place[] {
  const ends: number[] = [];
  const out: Place[] = new Array(xs.length);
  [...xs.keys()].sort((a, b) => xs[a] - xs[b]).forEach((i) => {
    const w = chars[i] * em;
    const flip = xs[i] + w > right;
    const x = flip ? Math.min(right, Math.max(xs[i] + 4, w)) : xs[i];
    const start = flip ? x - w : x;
    let lane = ends.findIndex((e) => e + 6 < start);
    if (lane < 0) lane = ends.length < lanes ? ends.length : lanes - 1;
    ends[lane] = start + w;
    out[i] = { x, anchor: flip ? 'end' : 'start', lane };
  });
  return out;
}

/** The shortcuts of a send to what it was about: the cluster of each photo (the journal keeps their titles only), once each. */
export function clustersOf(m: Pick<MessageSent, 'clusters'>): { link: string; label: string }[] {
  return [...new Set(m.clusters)].filter((c) => c !== '').map((c) => ({ link: `/c/${encodeURIComponent(c)}`, label: c }));
}

type Say = (key: string, vars?: Record<string, string>) => string;

/** What a channel is called: the alerts, a team (its name from the recipients, else read in the channel), or a dash for the free mail. */
export const channelName = (ch: string, recipients: Pick<MessageRecipient, 'channel' | 'team'>[], say: Say): string =>
  ch === 'mail' ? say('compose.to.alerts') : ch ? say('compose.to.team', { team: recipients.find((r) => r.channel === ch)?.team ?? ch.split(':')[1] ?? ch }) : '—';

/** What a send came to, as the screen of the send said it: the title, then the cause or the advice. */
export const outcomeOf = (m: MessageSent, say: Say): string =>
  m.state === 'failed'
    ? failureText(m, say)
    : m.state === 'unknown'
      ? `${say('compose.result.unknown.title')} ${say('compose.result.unknown')}`
      : say(`compose.state.${m.state}`);
