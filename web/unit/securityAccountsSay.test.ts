// What the page of the accounts says of an end without a topic, and of brokers that do not all answer alike: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { SCRAMUser } from '../src/lib/api/security.ts';

// The sentences are told by their keys: what is chosen counts here, not how it is written.
const stubs: Record<string, string> = {
  '../../../lib/i18n': 'export const t = (k, v = {}) => [k, ...Object.values(v)].join(" "); export const tn = (k, n, v = {}) => t(k, v);',
  '../../../lib/format': 'export const num = String;',
  '../../../lib/actions': 'export const compactRanges = (l) => l.join("+");',
};
registerHooks({
  resolve: (specifier, context, next) =>
    context.parentURL?.endsWith('accounts/say.ts') && specifier in stubs ? { url: `data:text/javascript,${encodeURIComponent(stubs[specifier])}`, shortCircuit: true } : next(specifier, context),
});
const { endSaid, listenerWhy } = await import('../src/pages/security/accounts/say.ts');

const holds = (acl_count?: number, admin = false) => ({ acl_count, admin }) as SCRAMUser;

test('an account whose ACLs are on a consumer group has no topic; one without ACL has nothing in its name', () => {
  assert.equal(endSaid(holds(1), 'none', 'reads'), 'securityAccounts.end.noTopic');
  assert.equal(endSaid(holds(0), 'none', 'writes'), 'securityAccounts.end.none');
  assert.equal(endSaid(holds(), 'unread', 'reads'), 'securityAccounts.end.unread');
  assert.equal(endSaid(holds(1), 'all', 'writes'), 'securityAccounts.end.all');
});

test('an account that configures the brokers writes that, and reads no topic; the topics come first when it writes some', () => {
  assert.equal(endSaid(holds(1, true), 'none', 'writes'), 'securityAccounts.end.admin');
  assert.equal(endSaid(holds(1, true), 'none', 'reads'), 'securityAccounts.end.noTopic');
  assert.equal(endSaid(holds(1, true), 'all', 'writes'), 'securityAccounts.end.all');
});

test('brokers that are each stopped by a rule of their own are told apart, as those that disagree are', () => {
  const by_broker = [
    { brokers: [1, 4], state: 'unknown' as const, why_code: 'rule' as const, why_n: 1 },
    { brokers: [2], state: 'unknown' as const, why_code: 'rule' as const, why_n: 2 },
  ];
  const lines = 'securityCertificate.brokers 1+4 securityAccounts.listenerWhy.rule 1\nsecurityCertificate.brokers 2 securityAccounts.listenerWhy.rule 2';
  assert.equal(listenerWhy({ why_code: 'rule', by_broker }), lines);
  assert.equal(listenerWhy({ why_code: 'disagree', by_broker }), lines);
  assert.equal(listenerWhy({ why_code: 'rule', why_n: 3 }), 'securityAccounts.listenerWhy.rule 3');
});
