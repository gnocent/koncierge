// The channels of the notifications: what the panel works out from the settings it reads. Pure, so that it is tested outside the browser.
import type { ChannelType } from './api';
import type { OutgoingChannel } from './api/compose';

export const CHANNEL_TYPES: ChannelType[] = ['generic', 'teams', 'mattermost', 'template'];

/** The caps offered, in messages per hour (0: none); one that is set and is not among them gets its own block. */
export const CAP_STEPS = [0, 10, 20, 50];

export const capChoices = (cur: number): number[] => [...new Set([...CAP_STEPS, cur])].sort((a, b) => a - b);

/** The most that a channel may be set to, as the server checks it. */
export const CAP_MAX = 1000;

/** Whether a typed cap is one that the server accepts. */
export const capValid = (n: number): boolean => Number.isInteger(n) && n >= 0 && n <= CAP_MAX;

/** One entry of `alerts.notify.channels`, as written in the section: only what the person set. */
export interface ChannelEntry {
  channel: string;
  min_severity?: string;
  reminder?: string;
  type?: string;
  template?: string;
  max_per_hour?: number;
}

/**
 * The channels of the section with one of them changed. The entry read is kept whole (its type, its template, its cap),
 * the change is laid over it: a change of severity must not erase what the panel does not show. A type other than Gabarit drops the template.
 */
export function withChannel(channels: ChannelEntry[] | undefined, channel: string, change: Partial<ChannelEntry>): ChannelEntry[] {
  const list = channels ?? [];
  const old = list.find((c) => c.channel === channel);
  const entry: ChannelEntry = { ...old, ...change, channel };
  // A template only goes with the type Gabarit: the server refuses one beside any other type.
  if (entry.type !== 'template') delete entry.template;
  return [...list.filter((c) => c.channel !== channel), entry];
}

/** The variables of a template, as the server knows them (the figure 6b); the server says them again with an error. */
export const TEMPLATE_VARS = ['Titre', 'Gravite', 'Cluster', 'Type', 'Objets_liste', 'Depuis', 'Lien', 'Que_faire'];

/** What the editor starts from when a type Gabarit is chosen and none is saved. */
export const TEMPLATE_START = '{"titre": "{{.Titre}}",\n "gravite": "{{.Gravite}}",\n "cluster": "{{.Cluster}}",\n "que_faire": "{{.Lien}}"}';

/**
 * A channel that failed and sends again: its failure has no try left (`tries` is absent once given up) and it sent since the failure began.
 * What it gave up stays given up, but it is no longer « down »: one rule for Canaux and Courriers.
 */
export function restarted(c: Pick<OutgoingChannel, 'failing' | 'last'> | undefined): boolean {
  const f = c?.failing;
  return !!f && f.tries === undefined && c.last !== undefined && c.last >= f.since;
}
