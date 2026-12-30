// The way of what did not arrive to a recipient, step by step. Pure.
import type { MessagesOutgoing, OutgoingMail, OutgoingMessageRef } from '../../lib/api/compose';
import { restarted } from '../../lib/channels.ts';
import type { Item, Line } from './read.ts';

export const REASONS = ['timeout', 'refused', 'dns', 'tls', 'status', 'smtp', 'config', 'other'] as const;
export type Reason = (typeof REASONS)[number];
export type StepState = 'ok' | 'bad' | 'unknown';

export interface Failure {
  /** The relay of the mail no longer answers: how many recipients it starves. */
  relay?: number;
  since?: number;
  reason: Reason;
  /** Written, joined, accepted, received. */
  steps: StepState[];
  refused?: { code: number; address: string };
  waiting: number;
  /** No new try is planned: said by the server, or a mail refused. */
  givenUp: boolean;
  tries?: number;
  max?: number;
  next?: number;
  text?: string;
  alert?: { cluster: string; id: number; title: string };
  /** What was lost when no alert says it: an approval request or an event. */
  message?: OutgoingMessageRef;
  /** The mail refused, when it is one. */
  mail?: OutgoingMail;
}

export const reasonOf = (r: string | undefined): Reason => REASONS.find((x) => x === r) ?? 'other';
// An answer that refuses has joined the other end; a cause the server could not class says nothing of the way past the writing.
const stepsOf = (stop: number | undefined): StepState[] => [0, 1, 2, 3].map((k) => (k < (stop ?? 1) ? 'ok' : k === stop ? 'bad' : 'unknown'));
const stopOf = (r: Reason) => (r === 'other' ? undefined : r === 'status' || r === 'smtp' ? 2 : 1);

/**
 * What a message given up is called: an approval says its request and what came of it (« Demande refusée : supprimer un topic, orders »),
 * an event and an abandon written before the request was kept keep the title the server gave; a request whose result Kafka did not give says so
 * (« Résultat inconnu : … »), never « échouée ».
 */
export function messageTitle(m: { kind: string; title: string; approval?: { state: string; kind: string; target: string; unknown?: boolean } }, t: (key: string, vars?: Record<string, string>) => string): string {
  const a = m.kind === 'approval' ? m.approval : undefined;
  if (!a) return m.title;
  const key = `approval.kind.${a.kind}`;
  const said = t(key);
  const gesture = said === key ? a.kind : said.charAt(0).toLowerCase() + said.slice(1);
  return t(`mlb.approval.${a.unknown ? 'unknown' : a.state}`, { what: a.target ? `${gesture}, ${a.target}` : gesture });
}

/** What an item is called, everywhere it is named (drawing, reader of the screen, search, export): a message given up by its title above, else its subject. */
export const itemName = (i: Pick<Item, 'message' | 'subject'>, t: Parameters<typeof messageTitle>[1]): string => (i.message ? messageTitle(i.message, t) : i.subject);

/** The way of what did not arrive on a line; none for a channel that sends again: what it gave up is said by the line, not as a failure. */
export function failureOf(data: MessagesOutgoing, line: Line): Failure | undefined {
  const f = restarted(line.channel) ? undefined : line.channel?.failing;
  if (f) {
    const reason = reasonOf(f.reason);
    const givenUp = line.state === 'given_up';
    return {
      relay: data.relay?.channels.includes(line.key) ? data.relay.channels.length : undefined,
      since: f.since, reason, steps: stepsOf(stopOf(reason)), waiting: line.waiting, givenUp,
      tries: f.tries, max: f.max, next: f.next, text: f.text, alert: f.alert, message: f.message,
    };
  }
  const mail = line.items.flatMap((i) => (i.mail?.state === 'failed' ? [i.mail] : [])).sort((a, b) => b.at - a.at)[0];
  // A channel given up with no failure to tell (it should not happen) is down, never « all well ».
  if (!mail) return line.state === 'given_up' && !restarted(line.channel) ? { reason: 'other', steps: stepsOf(undefined), waiting: line.waiting, givenUp: true } : undefined;
  const reason = reasonOf(mail.reason);
  return { since: mail.at, reason, steps: stepsOf(mail.refused ? 2 : stopOf(reason)), refused: mail.refused, waiting: line.waiting, givenUp: true, mail };
}
