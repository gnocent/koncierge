// What the detail of an account says of one of its limits. Pure: the words are given.
import type { SCRAMUser } from '../../../lib/api/security';

type Rule = NonNullable<SCRAMUser['quotas']>[string];

/** The figure alone when the rule is the account's own, else followed by whose it is. */
export function quotaValue(figure: string, rule: Pick<Rule, 'entity' | 'default'>, account: string, words: (entity: Rule['entity']) => string, byDefault: string): string {
  const own = !rule.default && rule.entity.length === 1 && rule.entity[0].type === 'user' && rule.entity[0].name === account;
  return own ? figure : `${figure}, ${rule.default ? byDefault : words(rule.entity)}`;
}
