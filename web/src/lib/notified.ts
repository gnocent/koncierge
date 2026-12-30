// What the journal says of an event that woke a rule of alerts.events: where the notification went,
// in words ("Webhook des alertes, Paiement").
import type { NotifiedRule } from './api';
import { channelLabel } from './alerts';

/** The channels of a rule, in clear and without repeating one: a global one by its kind, a team's by the team. */
export function channelsText(n: NotifiedRule): string {
  const out: string[] = [];
  for (const c of n.channels) {
    const label = channelLabel(c.team ? `team:${c.team}:${c.kind}` : c.kind) + (c.team && c.kind === 'mail' ? ' (mail)' : '');
    if (!out.includes(label)) out.push(label);
  }
  return out.join(', ');
}
