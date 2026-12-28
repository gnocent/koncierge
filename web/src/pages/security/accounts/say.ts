// The sentence of the verdict in the words of the page.
import { num } from '../../../lib/format';
import { t, tn, type Key, type PluralKey } from '../../../lib/i18n';
import type { Ends, Shared, Verdict } from './model';

export function accountsSentence(v: Verdict): string {
  if (v.code === 'weak') return tn('securityAccounts.verdict.weak' as PluralKey, v.n!, { n: num(v.n) });
  if (v.code !== 'review') return t(`securityAccounts.verdict.${v.code}` as Key);
  return v.n === undefined ? t('securityAccounts.verdict.review_some') : tn('securityAccounts.verdict.review' as PluralKey, v.n, { n: num(v.n) });
}

/** The reasons of the accounts to review, those of none left out. */
export function accountsReasons(v: Verdict): string {
  return Object.entries(v.why ?? {})
    .filter(([, n]) => n)
    .map(([reason, n]) => tn(`securityAccounts.why.${reason}` as PluralKey, n, { n: num(n) }))
    .join(', ');
}

/** What an account reads or writes in its own name, with what every account adds to it. Rights not read, or all of them, take nothing more. */
export function withShared(own: string, e: Ends, shared: Shared): string {
  if (e.state === 'unread' || e.state === 'all' || shared === 'none') return own;
  return t(shared === 'some' ? 'securityAccounts.end.shared' : 'securityAccounts.end.sharedUnknown', { own });
}
