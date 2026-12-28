// The way of what did not arrive to a recipient, step by step. Pure.
import type { MessagesOutgoing, OutgoingMail } from '../../lib/api/compose';
import type { Line } from './read.ts';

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
  /** The mail refused, when it is one. */
  mail?: OutgoingMail;
}

const reasonOf = (r: string | undefined): Reason => REASONS.find((x) => x === r) ?? 'other';
// An answer that refuses has joined the other end; a cause the server could not class says nothing of the way past the writing.
const stepsOf = (stop: number | undefined): StepState[] => [0, 1, 2, 3].map((k) => (k < (stop ?? 1) ? 'ok' : k === stop ? 'bad' : 'unknown'));
const stopOf = (r: Reason) => (r === 'other' ? undefined : r === 'status' || r === 'smtp' ? 2 : 1);

export function failureOf(data: MessagesOutgoing, line: Line): Failure | undefined {
  const f = line.channel?.failing;
  if (f) {
    const reason = reasonOf(f.reason);
    const givenUp = line.state === 'given_up';
    return {
      relay: data.relay?.channels.includes(line.key) ? data.relay.channels.length : undefined,
      since: f.since, reason, steps: stepsOf(stopOf(reason)), waiting: line.waiting, givenUp,
      tries: f.tries, max: f.max, next: f.next, text: f.text, alert: f.alert,
    };
  }
  const mail = line.items.flatMap((i) => (i.mail?.state === 'failed' ? [i.mail] : [])).sort((a, b) => b.at - a.at)[0];
  if (!mail) return undefined;
  const reason = reasonOf(mail.reason);
  return { since: mail.at, reason, steps: stepsOf(mail.refused ? 2 : stopOf(reason)), refused: mail.refused, waiting: line.waiting, givenUp: true, mail };
}
