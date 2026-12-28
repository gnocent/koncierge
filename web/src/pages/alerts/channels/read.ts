// What the screen of the channels makes of its readings: one line per channel set, what it is set to, what left and in which state it
// is. A channel removed from the settings is not drawn: it is in Courriers. Pure.
import type { AlertList, ChannelSetting, EventSeverity, FollowedAlert } from '../../../lib/api/alerts';
import type { MessagesOutgoing, OutgoingChannel } from '../../../lib/api/compose';

/** What the list of the alerts says of a team. */
export type ChannelTeam = NonNullable<AlertList['teams']>[number];

export const GRAVITIES: EventSeverity[] = ['severe', 'warn', 'info'];
/** The place of a gravity, the worst first: a channel hears the places up to that of its minimum. */
export const RANK: Record<EventSeverity, number> = { severe: 0, warn: 1, info: 2 };

const DAYS = 7;

/** The state of a channel. `unread`: its sends are not read; the others say the first thing that is true of it. */
export type StateKind = 'unread' | 'failing' | 'given_up' | 'restarted' | 'mail_refused' | 'trial_refused' | 'unsure' | 'sending' | 'idle' | 'tried' | 'sent';
export type Tone = 'bad' | 'warn' | 'mute' | 'ok';

const TONE: Record<StateKind, Tone> = {
  unread: 'mute',
  failing: 'bad',
  given_up: 'bad',
  restarted: 'warn',
  mail_refused: 'warn',
  trial_refused: 'warn',
  unsure: 'warn',
  sending: 'mute',
  idle: 'mute',
  tried: 'ok',
  sent: 'ok',
};

/** A day of the viewer; `sent` null: not counted then, which is not nothing sent. */
export interface Day {
  from: number;
  sent: number | null;
  failing: boolean;
}

export interface Channel {
  setting: ChannelSetting;
  id: string;
  /** Common: it hears every team, on every cluster. */
  team?: string;
  owned?: ChannelTeam;
  kind: StateKind;
  tone: Tone;
  out?: OutgoingChannel;
  sent: number;
  last?: number;
  held: number;
  /** Alerts of the period by gravity; null when not read. */
  alerts: Record<EventSeverity, number> | null;
  /** Absent: not read, which is not zero. */
  waiting?: number;
  givenUp?: number;
  refused?: number;
  unsure?: number;
  days: Day[] | null;
  /** The title of the last alert that arrived on it. */
  lastReceived?: string;
}

export interface Screen {
  at: number;
  channels: Channel[];
  /** Teams of the cluster without a channel of their own; null when not read. */
  bare: ChannelTeam[] | null;
  /** The alerts going on, by gravity: what would be received where no channel is set. */
  open: Record<EventSeverity, FollowedAlert[]>;
  /** Null while what left is not read. */
  out: MessagesOutgoing | null;
  /** The alerts of the period by gravity; null when not counted for the caller, which is not zero. */
  rung: NonNullable<MessagesOutgoing['rung']> | null;
  /** When the sends shown were read, set once reading them again fails. */
  stale?: number;
  publicUrl: string;
  delay: NonNullable<AlertList['delay']> | null;
  /** Set when the count started within the seven days. */
  countedSince?: number;
}

function kindOf(c: OutgoingChannel): StateKind {
  const f = c.failing;
  if (f && f.tries !== undefined) return 'failing';
  if (f || c.state === 'given_up') return c.last !== undefined && f !== undefined && c.last >= f.since ? 'restarted' : 'given_up';
  if (c.refused) return 'mail_refused';
  if (c.last_trial && !c.last_trial.ok && c.last_trial.at > (c.last ?? 0)) return 'trial_refused';
  if (c.unsure) return 'unsure';
  if (c.state === 'sending') return 'sending';
  if (!c.sent) return c.last_trial?.ok ? 'tried' : 'idle';
  return 'sent';
}

/** The first hour of each of the seven days that end with that of `at`, the oldest first, and the start of the next one. */
function dayStarts(at: number): number[] {
  return Array.from({ length: DAYS + 1 }, (_, i) => {
    const d = new Date(at);
    d.setHours(0, 0, 0, 0);
    d.setDate(d.getDate() - (DAYS - 1) + i);
    return d.getTime();
  });
}

function daysOf(c: OutgoingChannel, starts: number[], countedSince: number): Day[] {
  return starts.slice(0, DAYS).map((from, i) => {
    const to = starts[i + 1];
    const sent = c.days.reduce((s, [at, n]) => (at >= from && at < to ? s + n : s), 0);
    // A day that ends after the failure began stays red.
    return { from, sent: to <= countedSince && !sent ? null : sent, failing: c.failing !== undefined && to > c.failing.since };
  });
}

export function read({ list, out, teams, at, stale }: { list: AlertList; out: MessagesOutgoing | null; teams: ChannelTeam[] | null; at: number; stale?: number }): Screen {
  // Who operates nothing reads no send: the settings alone, with no failure and no green.
  const readable = out !== null && out.scope?.clusters !== 0;
  const counted = out?.counted_since ?? 0;
  const starts = dayStarts(at);
  const channels = (list.channel_settings ?? []).map((setting): Channel => {
    const id = setting.channel;
    const o = readable ? out.channels.find((c) => c.id === id) : undefined;
    const kind = o ? kindOf(o) : 'unread';
    return {
      setting,
      id,
      team: setting.team,
      owned: teams?.find((t) => t.name === setting.team),
      kind,
      // What is no longer read is never green.
      tone: stale !== undefined && TONE[kind] === 'ok' ? 'mute' : TONE[kind],
      out: o,
      sent: o?.sent ?? 0,
      last: o?.last,
      held: o?.held ?? 0,
      alerts: o?.alerts ?? null,
      waiting: o?.undelivered?.waiting,
      givenUp: o?.undelivered?.given_up,
      refused: o?.refused,
      unsure: o?.unsure,
      days: o ? daysOf(o, starts, counted) : null,
      lastReceived: o?.last_title,
    };
  });
  // Down first, then the common ones, then the busiest.
  channels.sort((a, b) => Number(b.tone === 'bad') - Number(a.tone === 'bad') || Number(!b.team) - Number(!a.team) || b.sent - a.sent || a.id.localeCompare(b.id));
  const running = (list.items ?? []).filter((a) => !a.gone);
  return {
    at,
    channels,
    bare: teams?.filter((t) => !t.channels?.length) ?? null,
    open: { severe: running.filter((a) => a.severity === 'severe'), warn: running.filter((a) => a.severity === 'warn'), info: running.filter((a) => a.severity === 'info') },
    out,
    rung: (readable && out.rung) || null,
    stale,
    publicUrl: list.public_url,
    delay: list.delay ?? null,
    countedSince: counted > starts[0] ? counted : undefined,
  };
}
