import { test, expect } from '@playwright/test';
import { accountCard, accountCards, ITER_MAX, ITER_MIN } from '../src/lib/accountCards';
import type { SCRAMUser, SecurityOverview } from '../src/lib/api';

// v34 O1.22: the cards of the SCRAM accounts, outside the browser (pure function).
type Settings = SecurityOverview['settings'];
const settings: Settings = { super_users_known: true, super_users: ['User:admin'], allow_everyone_if_no_acl: false };
const user = (name: string, its: [string, number][], team?: string): SCRAMUser => ({ name, mechanisms: its.map(([mechanism, iterations]) => ({ mechanism, iterations })), team });

test.describe('the cards of the accounts', () => {
  test('mechanisms by their figure, the weakest iterations, the gauge from 4 096 to 16 384', () => {
    const c = accountCard(user('alice', [['SCRAM-SHA-256', 8_192], ['SCRAM-SHA-512', 12_288]], 'paiement'), settings);
    expect(c.principal).toBe('User:alice');
    expect(c.mechanisms.map((m) => m.short)).toEqual(['256', '512']);
    expect(c.iterations).toBe(8_192);
    expect(c.gauge).toBe(39);
    expect(c.low).toBe(false);
    expect(c.team).toBe('paiement');
    expect(accountCard(user('top', [['SCRAM-SHA-512', ITER_MAX]]), settings).gauge).toBe(100);
    expect(accountCard(user('too-high', [['SCRAM-SHA-512', 99_999]]), settings).gauge).toBe(100);
  });

  test('amber at the minimum, and the bar is never empty', () => {
    const c = accountCard(user('legacy', [['SCRAM-SHA-256', ITER_MIN], ['SCRAM-SHA-512', 10_000]]), settings);
    expect(c.low).toBe(true);
    expect(c.iterations).toBe(ITER_MIN);
    expect(c.gauge).toBe(8);
    expect(accountCard(user('none', []), settings)).toMatchObject({ iterations: 0, low: false, gauge: 8 });
  });

  test('a super user is told by the settings, unknown when the brokers hide them', () => {
    expect(accountCard(user('admin', [['SCRAM-SHA-512', 8_192]]), settings).superUser).toBe(true);
    expect(accountCard(user('alice', [['SCRAM-SHA-512', 8_192]]), settings).superUser).toBe(false);
    expect(accountCard(user('admin', [['SCRAM-SHA-512', 8_192]]), { super_users_known: false }).superUser).toBeNull();
    expect(accountCard(user('admin', [['SCRAM-SHA-512', 8_192]]), { super_users_known: true }).superUser).toBe(false);
  });

  test('the order: by team (none last), or by iterations, the fewest first; the name settles a tie', () => {
    const items = [user('c', [['SCRAM-SHA-512', 8_192]]), user('b', [['SCRAM-SHA-512', 4_096]], 'zeta'), user('a', [['SCRAM-SHA-512', 8_192]], 'alpha'), user('d', [['SCRAM-SHA-512', 4_096]], 'alpha')];
    expect(accountCards(items, settings).map((c) => c.name)).toEqual(['a', 'd', 'b', 'c']);
    expect(accountCards(items, settings, 'iterations').map((c) => c.name)).toEqual(['b', 'd', 'a', 'c']);
    expect(accountCards([], settings)).toEqual([]);
    expect(items.map((u) => u.name)).toEqual(['c', 'b', 'a', 'd']);
  });
});
