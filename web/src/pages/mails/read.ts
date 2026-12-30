// What the board of the mails makes of a reading: the alerts and the mails as items of one shape, and the lines they stand on, by recipient
// or by genre. Pure. Only what left counts as sent: a mail refused or of unknown fate, an alert given up or kept by the cap, do not. An approval
// request or an event given up is no alert and no mail: it only ever shows as lost, and it never counts as sent.
import type { ChannelState, MessagesOutgoing, OutgoingAlert, OutgoingChannel, OutgoingMail, OutgoingMessage } from '../../lib/api/compose';
import type { Tr } from '../../lib/fleetSummary';

export const GENRES = ['alert', 'incident', 'dossier', 'free', 'approval', 'event'] as const;
export type Genre = (typeof GENRES)[number];
/** The genres of which the server only knows the messages given up: nothing is said of what left. */
export const LOST_ONLY: readonly Genre[] = ['approval', 'event'];
export const unsent = (l: Pick<Line, 'genre'>): boolean => !!l.genre && LOST_ONLY.includes(l.genre);
export type ItemState = 'sent' | 'late' | 'held' | 'refused' | 'unsure' | 'sending' | 'lost';

export interface Item {
  key: string;
  genre: Genre;
  /** The channels it was for; `''` for a mail with none. */
  channels: string[];
  subject: string;
  /** First and last send (ms); one moment for a mail. */
  at: number;
  last: number;
  /** How many messages left. */
  sent: number;
  state: ItemState;
  alert?: OutgoingAlert;
  mail?: OutgoingMail;
  message?: OutgoingMessage;
}

export interface Line {
  /** The channel, or the genre. */
  key: string;
  channel?: OutgoingChannel;
  genre?: Genre;
  items: Item[];
  sent: number;
  /** Not arrived, queued. */
  waiting: number;
  /** Mails refused. */
  refused: number;
  held: number;
  unsure: number;
  /** Given up with no new try: the alerts of the channel and its messages (approval, event). */
  lost: number;
  /** Counted on lists that were cut, no served channel giving the counts: every one is a floor. */
  floor?: boolean;
  state: ChannelState;
  tone?: 'bad' | 'warn';
}

const MAIL_STATE: Record<OutgoingMail['state'], ItemState> = { sent: 'sent', failed: 'refused', unknown: 'unsure', sending: 'sending' };
const RANK: Record<ChannelState, number> = { failing: 5, given_up: 4, mail_failed: 3, unsure: 2, sending: 1, ok: 0 };
export const toneOf = (s: ChannelState): Line['tone'] => (RANK[s] >= 3 ? 'bad' : s === 'unsure' ? 'warn' : undefined);

export function itemsOf(data: MessagesOutgoing): Item[] {
  const alerts = (data.alerts ?? []).map((a): Item => ({
    key: `a:${a.cluster}:${a.id}:${a.channel}`,
    genre: 'alert',
    channels: [a.channel],
    subject: a.title,
    at: a.first,
    last: a.last,
    sent: a.sent,
    state: a.error ? 'late' : a.sent > 0 ? 'sent' : 'held',
    alert: a,
  }));
  const mails = data.mails.map((m): Item => ({
    key: `m:${m.id}`,
    genre: m.template || 'free',
    channels: m.channels?.length ? m.channels : [''],
    subject: m.subject,
    at: m.at,
    last: m.at,
    sent: m.state === 'sent' ? 1 : 0,
    state: MAIL_STATE[m.state],
    mail: m,
  }));
  const messages = (data.messages ?? []).map((m, k): Item => ({
    key: `l:${k}:${m.cluster}:${m.kind}:${m.at}:${m.channel}`,
    genre: m.kind,
    channels: [m.channel],
    subject: m.title,
    at: m.at,
    last: m.at,
    sent: 0,
    state: 'lost',
    message: m,
  }));
  return [...alerts, ...mails, ...messages];
}

/** A count of a column is only a floor when the list it is made from was cut: `≥`, never a plain number. */
export function cut(data: MessagesOutgoing, by: 'to' | 'genre', col: 'sent' | 'waiting' | 'refused' | 'unsure' | 'held' | 'lost'): boolean {
  if (by === 'genre') return !!(data.partial || data.mails_partial || data.messages_partial);
  return (!!data.mails_partial && (col === 'refused' || col === 'unsure')) || (!!data.messages_partial && col === 'lost');
}
export const atLeast = (n: number, short: boolean): string => `${short ? '≥ ' : ''}${n.toLocaleString()}`;

/** The counts of a row as the drawing and the column on the right say them: the floors are those of the table. */
export function countsOf(line: Pick<Line, 'waiting' | 'refused' | 'unsure' | 'held' | 'sent' | 'lost' | 'floor'>, short: (col: Parameters<typeof cut>[2]) => boolean) {
  const of = (n: number, is: boolean) => ({ n, text: atLeast(n, is || !!line.floor) });
  return {
    late: of(line.waiting + line.refused + line.lost, short('waiting') || short('refused') || short('lost')),
    lost: of(line.lost, short('lost')),
    refused: of(line.refused, short('refused')),
    waiting: of(line.waiting, short('waiting')),
    unsure: of(line.unsure, short('unsure')),
    held: of(line.held, short('held')),
    sent: of(line.sent, short('sent')),
  };
}

const count = (items: Item[], s: ItemState) => items.filter((i) => i.state === s).length;
// An alert the server says given up is no longer waiting: it is lost, like a message, whatever the drawing (`late`) shows.
const givenUp = (i: Item) => i.state === 'late' && !!i.alert?.given_up;
const waitingOf = (items: Item[]) => items.filter((i) => i.state === 'late' && !givenUp(i)).length;
const lostOf = (items: Item[]) => items.filter((i) => i.state === 'lost' || givenUp(i)).length;

const stateOfItems = (items: Item[]): ChannelState =>
  waitingOf(items) ? 'failing' : lostOf(items) ? 'given_up' : count(items, 'refused') ? 'mail_failed' : count(items, 'unsure') ? 'unsure' : count(items, 'sending') ? 'sending' : 'ok';

const ordered = (lines: Line[]): Line[] =>
  lines.sort((a, b) => RANK[b.state] - RANK[a.state] || b.waiting + b.refused + b.lost - (a.waiting + a.refused + a.lost) || b.sent - a.sent || a.key.localeCompare(b.key));

/** One line per recipient: the counts and the state are the server's; a channel the items name and the list does not keeps its line. */
export function linesByRecipient(data: MessagesOutgoing): Line[] {
  const items = itemsOf(data);
  const of = new Map<string, Item[]>();
  for (const c of data.channels) of.set(c.id, []);
  for (const i of items) for (const ch of i.channels) of.set(ch, [...(of.get(ch) ?? []), i]);
  return ordered(
    [...of].map(([key, list]): Line => {
      const channel = data.channels.find((c) => c.id === key);
      const state = channel?.state ?? stateOfItems(list);
      return {
        key,
        channel,
        items: list,
        floor: !channel && !!(data.partial || data.mails_partial),
        sent: channel ? channel.sent : list.reduce((s, i) => s + i.sent, 0),
        waiting: channel?.waiting ?? waitingOf(list),
        refused: count(list, 'refused'),
        held: channel ? channel.held : count(list, 'held'),
        unsure: count(list, 'unsure'),
        lost: channel ? (channel.undelivered?.given_up ?? 0) + (channel.lost ?? 0) : lostOf(list),
        state,
        tone: toneOf(state),
      };
    }),
  );
}

/** One line per genre, counted on the items: the alerts are then those the answer lists (`partial` beyond). */
export function linesByGenre(data: MessagesOutgoing): Line[] {
  const items = itemsOf(data);
  return GENRES.flatMap((genre): Line[] => {
    const list = items.filter((i) => i.genre === genre);
    if (!list.length) return [];
    const state = stateOfItems(list);
    return [{ key: genre, genre, items: list, sent: list.reduce((s, i) => s + i.sent, 0), waiting: waitingOf(list), refused: count(list, 'refused'), held: count(list, 'held'), unsure: count(list, 'unsure'), lost: lostOf(list), state, tone: toneOf(state) }];
  });
}

export function lineName(line: Line, { t }: Tr): string {
  if (line.genre) return t(`mlb.genre.${line.genre}`);
  if (line.channel?.team) return line.channel.team;
  return line.key === 'mail' ? t('mlb.to.alerts') : line.key === 'webhook' ? t('mlb.to.webhook') : line.key || '—';
}

/** The server's totals when it gives them, else counted on what it does give. */
export function totalOf(data: MessagesOutgoing): NonNullable<MessagesOutgoing['total']> {
  if (data.total) return data.total;
  const mails = (s: string) => data.mails.filter((m) => m.state === s).length;
  const sum = (f: (c: OutgoingChannel) => number) => data.channels.reduce((s, c) => s + f(c), 0);
  return { sent: sum((c) => c.sent), waiting: sum((c) => c.waiting ?? 0), failed: mails('failed') + (data.messages?.length ?? 0), unsure: mails('unknown') };
}

/** `reserved` says that the screen is not for this reader, never what it keeps from them; `empty`: nothing to draw. */
export function pageState(data: MessagesOutgoing): 'reserved' | 'empty' | 'full' {
  if (data.reserved) return 'reserved';
  const { sent, waiting, failed, unsure } = totalOf(data);
  const nothing = !sent && !waiting && !failed && !unsure && !data.alerts?.length && !data.mails.length && !data.messages?.length && !data.channels.some((c) => c.held);
  return nothing ? 'empty' : 'full';
}

/** The kind written beside a name; the two global channels say theirs in their name. */
export const kindOf = (line: Line): OutgoingChannel['kind'] | undefined =>
  line.channel && (line.channel.team || (line.key !== 'mail' && line.key !== 'webhook')) ? line.channel.kind : undefined;

/** The recipient picked; the first failing one (`broken`) while the reader has picked nothing. */
export function chosenLine(lines: Line[], at: { by: 'to' | 'genre'; channel?: string; id?: number }, stacked: boolean, broken: Line | undefined): Line | undefined {
  const key = at.channel ?? (at.by === 'to' && !at.id && !stacked ? broken?.key : undefined);
  return lines.find((l) => l.key === key);
}
