import { leadersAway } from './actions';
import type { AuditEntry } from './api';
import { askedBy, wayOf } from './audit';
import { num } from './format';
import { t, tk } from './i18n';

/** How an entry came when it is not by a screen: through an access and in whose name, a token, the assistant. */
export function sayWay(e: AuditEntry): string {
  const way = wayOf(e);
  if (way.via === 'ui') return '';
  if (way.via === 'platform') return t('audit.way.platform', { who: e.actor, name: way.platform ?? '' });
  if (way.token) return t('audit.way.token', { token: way.token });
  return t(way.door === 'mcp' ? 'audit.way.mcp' : way.door === 'panel' ? 'audit.way.panel' : 'audit.way.assistant');
}

/** Who asked for a gesture and who approved it, when it took two. */
export function sayAsked(e: AuditEntry): string {
  const { requestedBy, approvedBy } = askedBy(e);
  return requestedBy && approvedBy ? t('audit.asked', { who: requestedBy, approver: approvedBy }) : '';
}

// What the entries that are not actions of a cluster say besides their label: an access, an approval, a token. Words, not the keys of the details.
export function sayDetails(action: string, d: Record<string, unknown>): string {
  const n = (k: string) => num((d[k] as number) ?? 0);
  switch (action) {
    case 'platform.create':
      return t('audit.d.platformCreate', { groups: n('groups'), ips: n('allowed_ips') });
    case 'platform.refused_address':
      return t('audit.d.address', { address: String(d.address ?? '') });
    case 'platform.refused_person':
      return t('audit.d.person', { person: String(d.person ?? '') });
    case 'platform.enumeration':
      return t('audit.d.enumeration', { n: n('people_refused') });
    case 'token.create':
    case 'token.revoke':
      return d.name ? t('audit.d.token', { name: String(d.name) }) : '';
  }
  if (action.startsWith('approval.')) {
    const what = d.kind ? (leadersAway(String(d.kind), d) ? t('journal.action.placement.leadersAway') : tk(`journal.action.${d.kind}`, {}, String(d.kind))) : '';
    const reason = d.reason ? t('audit.d.reason', { reason: String(d.reason) }) : '';
    return [what, reason].filter(Boolean).join(' · ');
  }
  return '';
}
