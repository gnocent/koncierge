import { test, expect } from '@playwright/test';
import { quotaDefaults, securityFigures } from '../src/lib/securityFigures';
import type { Quota, SecurityOverview } from '../src/lib/api';

// v34 O1.18: the figures of the band of Security, outside the browser (pure function).
const AT = 1_000;
const overview = (o: Partial<SecurityOverview> = {}): SecurityOverview => ({
  acls: { state: 'ok', at: AT, count: 200, by_type: {}, denies: 50, tracking: { state: 'ok' } },
  users: { state: 'ok', at: AT, count: 8 },
  quotas: { state: 'ok', at: AT, count: 5 },
  settings: { super_users_known: true, super_users: ['User:admin', 'User:kafka'], allow_everyone_if_no_acl: false },
  authorizer: 'org.apache.kafka.metadata.authorizer.StandardAuthorizer',
  ...o,
});

test.describe('the figures of the band of Security', () => {
  test('a healthy cluster: authorizer without its package, supers, shares', () => {
    const f = securityFigures(overview(), { withoutAcl: 2, defaults: 3 });
    expect(f.status).toBe('ok');
    expect(f.authorizer).toBe('StandardAuthorizer');
    expect(f.supers).toEqual({ known: true, list: ['User:admin', 'User:kafka'] });
    expect(f.allowEveryone).toBe(false);
    expect(f.acls).toEqual({ readable: true, count: 200, denies: 50, denyShare: 25 });
    expect(f.accounts).toEqual({ count: 8, withoutAcl: 2, namedShare: 75 });
    expect(f.quotas).toEqual({ count: 5, defaults: 3 });
  });

  test('the counts not asked stay null, nothing is invented', () => {
    const f = securityFigures(overview());
    expect(f.accounts).toEqual({ count: 8, withoutAcl: null, namedShare: null });
    expect(f.quotas.defaults).toBeNull();
  });

  test('no ACL, no account: no share, never a division by zero', () => {
    const f = securityFigures(overview({ acls: { state: 'ok', at: AT, count: 0, by_type: {}, denies: 0, tracking: { state: 'ok' } }, users: { state: 'ok', at: AT, count: 0 } }), { withoutAcl: 0 });
    expect(f.acls.denyShare).toBeNull();
    expect(f.accounts.namedShare).toBeNull();
  });

  test('the states: no authorizer, ACLs unreadable, a silent source (the worst first)', () => {
    const none = overview({ acls: { state: 'no_authorizer', at: AT, count: 0, by_type: {}, denies: 0, tracking: { state: 'no_authorizer' } }, authorizer: undefined, settings: { super_users_known: false } });
    const f = securityFigures(none, { withoutAcl: 3 });
    expect(f.status).toBe('no_authorizer');
    expect(f.authorizer).toBeNull();
    expect(f.supers.known).toBe(false);
    expect(f.acls).toEqual({ readable: false, count: 0, denies: 0, denyShare: null });
    expect(f.accounts.withoutAcl).toBeNull();
    const denied = overview({ acls: { state: 'denied', at: AT, count: 0, by_type: {}, denies: 0, tracking: { state: 'denied' } } });
    expect(securityFigures(denied).status).toBe('unreadable');
    expect(securityFigures(denied, {}, true).status).toBe('mute');
    expect(securityFigures(none, {}, true).status).toBe('mute');
  });

  test('a quota is a default when a part of its entity has no name', () => {
    const q = (...e: [Quota['entity'][number]['type'], string][]): Quota => ({ entity: e.map(([type, name]) => ({ type, name })), values: {} });
    expect(quotaDefaults([q(['user', '']), q(['user', 'alice']), q(['client-id', ''], ['user', 'bob']), q(['ip', '10.0.0.1'])])).toBe(2);
    expect(quotaDefaults([])).toBe(0);
  });
});
