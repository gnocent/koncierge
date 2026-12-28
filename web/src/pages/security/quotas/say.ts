// The sentence of the verdict in the words of the page.
import { num } from '../../../lib/format';
import { t, tn, type Key, type PluralKey } from '../../../lib/i18n';
import type { QuotaEntity } from '../../../lib/api/security';
import type { Cell, Verdict } from './model';

export function quotasSentence(v: Verdict): string {
  return v.code === 'masked' ? tn('securityQuotas.verdict.masked' as PluralKey, v.n!, { n: num(v.n) }) : t(`securityQuotas.verdict.${v.code}` as Key);
}

/** Who an entity names, in the words of the drawing: a default says whom it takes. */
export function whoSaid(entity: QuotaEntity[]): string {
  return entity
    .map((e, i) => {
      if (e.name) return i ? `${e.type === 'client-id' ? 'client ' : ''}${e.name}` : e.name;
      return t(e.type === 'user' ? 'securityQuotas.eachAccount' : e.type === 'ip' ? 'securityQuotas.eachMachine' : 'securityQuotas.eachClient');
    })
    .join(' · ');
}

export const ruleSaid = (level: string) => t(`securityQuotas.rule.${level}` as Key);

/** Why a limit is what it is, said after its value. */
export function whySaid(c: Exclude<Cell, { state: 'by_account' }>): string {
  if (c.state === 'own') return t('securityQuotas.own');
  if (c.state === 'masked') return t('securityQuotas.maskedBy', { rule: t(`securityQuotas.the.${c.from}` as Key) });
  return t('securityQuotas.fallbackOf', { rule: ruleSaid(c.from) });
}
