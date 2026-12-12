// What the journal says of an event that woke a rule of alerts.events: where the notification went,
// in words ("webhook, équipe paiements").
import type { NotifiedRule } from './api';
import { t } from './i18n';

/** The channels of a rule, in clear and without repeating one: a global one by its kind, a team's by the team. */
export function channelsText(n: NotifiedRule): string {
  const out: string[] = [];
  for (const c of n.channels) {
    const label = c.team ? t('events.notifiedTeam', { name: c.team }) + (c.kind === 'mail' ? ' (mail)' : '') : c.kind;
    if (!out.includes(label)) out.push(label);
  }
  return out.join(', ');
}
