// The cards of the SCRAM accounts of Security (v34, O1.22): what each account says of itself, nothing read here (no clock, no language,
// no request). Kafka never gives the secret of an account: the name, the mechanisms and their iterations are all there is.
import type { SCRAMUser, SecurityOverview } from './api';

/** The iterations Kafka accepts for a SCRAM account: the gauge runs from the least to the most. */
export const ITER_MIN = 4_096;
export const ITER_MAX = 16_384;

export type AccountSort = 'team' | 'iterations';

export interface AccountCard {
  name: string;
  /** The principal of the account: `User:<name>`. */
  principal: string;
  /** The mechanisms, `short` being the figure that ends the name (`SCRAM-SHA-256` gives `256`). */
  mechanisms: { mechanism: string; short: string; iterations: number }[];
  /** The fewest iterations among the mechanisms: the weakest of the account. */
  iterations: number;
  /** The gauge of the iterations, 8 to 100 (never an empty bar). */
  gauge: number;
  /** At the minimum Kafka accepts: amber. */
  low: boolean;
  team?: string;
  /** The ACLs that name the account; absent when the server could not read them. */
  aclCount?: number;
  /** In `super.users`; null when the brokers do not say. */
  superUser: boolean | null;
}

export const gauge = (iterations: number): number => Math.round(Math.min(100, Math.max(8, 8 + ((iterations - ITER_MIN) / (ITER_MAX - ITER_MIN)) * 92)));

export function accountCard(u: SCRAMUser, settings: SecurityOverview['settings']): AccountCard {
  const iterations = u.mechanisms.length ? Math.min(...u.mechanisms.map((m) => m.iterations)) : 0;
  const principal = `User:${u.name}`;
  return {
    name: u.name,
    principal,
    mechanisms: u.mechanisms.map((m) => ({ mechanism: m.mechanism, short: m.mechanism.slice(-3), iterations: m.iterations })),
    iterations,
    gauge: gauge(iterations),
    low: iterations > 0 && iterations <= ITER_MIN,
    team: u.team,
    aclCount: u.acl_count,
    superUser: settings.super_users_known ? (settings.super_users ?? []).includes(principal) : null,
  };
}

/**
 * The cards, in the order asked: by team (the named teams in alphabetical order, those with none last) or by iterations (the fewest
 * first, the accounts to look at); the name settles a tie.
 */
export function accountCards(items: SCRAMUser[], settings: SecurityOverview['settings'], sort: AccountSort = 'team'): AccountCard[] {
  const cards = items.map((u) => accountCard(u, settings));
  const byName = (a: AccountCard, b: AccountCard) => a.name.localeCompare(b.name);
  return cards.sort((a, b) => {
    if (sort === 'iterations') return a.iterations - b.iterations || byName(a, b);
    if (!a.team !== !b.team) return a.team ? -1 : 1;
    return (a.team ?? '').localeCompare(b.team ?? '') || byName(a, b);
  });
}
