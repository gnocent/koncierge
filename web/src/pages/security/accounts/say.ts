// The sentence of the verdict in the words of the page.
import { compactRanges } from '../../../lib/actions';
import { num } from '../../../lib/format';
import { t, tn, type Key, type PluralKey } from '../../../lib/i18n';
import type { CertificateListener, ListenerWhy, NeverWhy, SCRAMUser, SecurityListener } from '../../../lib/api/security';
import type { Ends, Shared, Verdict } from './model';

export function accountsSentence(v: Verdict): string {
  if (v.code === 'never' || v.code === 'unknown_origin') return tn(`securityAccounts.verdict.${v.code}` as PluralKey, v.n ?? 0, { n: num(v.n) });
  if (v.code === 'weak') return tn('securityAccounts.verdict.weak' as PluralKey, v.n!, { n: num(v.n) });
  if (v.code !== 'review') return t(`securityAccounts.verdict.${v.code}` as Key);
  return v.n === undefined ? t('securityAccounts.verdict.review_some') : tn('securityAccounts.verdict.review' as PluralKey, v.n, { n: num(v.n) });
}

/** What the ACLs of the names never given are worth, said under their count. */
export const neverServes = (names: number, acls: number): string => (acls ? tn(`securityAccounts.fig.neverAcls${names > 1 ? 'Many' : ''}` as PluralKey, acls, { n: num(acls) }) : t('securityAccounts.fig.neverNoAcl'));

/** The reasons of the accounts to review, those of none left out. */
export function accountsReasons(v: Verdict): string {
  if (v.code === 'never') return neverServes(v.n ?? 0, v.acls ?? 0);
  if (v.code === 'unjudged') return t('securityAccounts.never.unjudged');
  return Object.entries(v.why ?? {})
    .filter(([, n]) => n)
    .map(([reason, n]) => tn(`securityAccounts.why.${reason}` as PluralKey, n, { n: num(n) }))
    .join(', ');
}

/** What an end without a topic to name says. An account whose ACLs are on a consumer group or on the cluster has no topic, but it has something in its name; the
 * one that configures the brokers writes that. */
export function endSaid(u: SCRAMUser, state: Exclude<Ends['state'], 'rows'>, side: 'reads' | 'writes'): string {
  if (state !== 'none') return t(`securityAccounts.end.${state}`);
  if (side === 'writes' && u.admin) return t('securityAccounts.end.admin');
  return t(u.acl_count ? 'securityAccounts.end.noTopic' : 'securityAccounts.end.none');
}

/** What an account reads or writes in its own name, with what every account adds to it. Rights not read, or all of them, take nothing more. */
export function withShared(own: string, e: Ends, shared: Shared): string {
  if (e.state === 'unread' || e.state === 'all' || shared === 'none') return own;
  return t(shared === 'some' ? 'securityAccounts.end.shared' : 'securityAccounts.end.sharedUnknown', { own });
}

/** Why the origin of an account is not known, in a sentence (for the bubble); empty when the account is of a known origin. */
export const unknownWhy = (u: SCRAMUser): string => (u.why ? t(`securityAccounts.unknownWhy.${u.why}` as Key) : '');

/** The advice on a name that no listener gives: what is wrong with it, and what to do. */
export const neverAdvice = (name: string, why: NeverWhy): string => t(`securityAccounts.todo.never.${why}` as Key, { name });

/** Why the names of a listener are not all computed: the server gives a code, and the setting itself for a class that is not Kafka's. Of
 * a certificate that the brokers do not read the same way, or that each stops at a rule of its own, what each one makes of it, a line a broker. */
export function listenerWhy(l: ListenerWhy & Pick<CertificateListener, 'by_broker'>): string {
  const code = l.why_code;
  if (l.by_broker?.length)
    return l.by_broker
      .map((b) => {
        const ids = compactRanges(b.brokers);
        return b.state === 'refused' ? tn('securityCertificate.brokersRefuse', b.brokers.length, { ids }) : tn('securityCertificate.brokers', b.brokers.length, { ids, what: b.state === 'named' ? (b.principal ?? '') : listenerWhy(b) });
      })
      .join('\n');
  return !code || code === 'class' || code === 'disagree' ? (l.why ?? '') : t(`securityAccounts.listenerWhy.${code}`, { n: l.why_n ?? 0 });
}

/** What a listener is, in the bubble of its column: whether it links the brokers, its rules, what keeps Koncierge from working its names out, and the client
 * that comes without a certificate. */
export const listenerSaid = (l: SecurityListener): string =>
  [
    l.name,
    l.inter ? t('securityAccounts.listener.inter') : '',
    l.rules ?? '',
    l.differs ? t('securityAccounts.listener.differs') : '',
    l.state === 'unknown' ? t('securityAccounts.listener.unknown', { why: listenerWhy(l) }) : l.why_code ? listenerWhy(l) : '',
  ]
    .filter(Boolean)
    .join('\n');

/** What one listener makes of the name of an account, as the mark of its column and its bubble. */
export function listenerCell(u: SCRAMUser, listener: string): { state: 'allow' | 'deny' | 'none' | 'partial'; bubble: string } {
  if (u.never) return { state: 'deny', bubble: t('securityAccounts.cell.never') };
  const n = u.names?.find((x) => x.listener === listener);
  if (n?.gives === 'yes') return { state: 'allow', bubble: t('securityAccounts.cell.yes') };
  if (n?.gives === 'no') return { state: 'none', bubble: n.name ? t('securityAccounts.cell.received', { name: n.name }) : t('securityAccounts.cell.no') };
  return { state: 'partial', bubble: t(n?.gives === 'unproven' ? 'securityAccounts.cell.unproven' : 'securityAccounts.cell.unknown') };
}
