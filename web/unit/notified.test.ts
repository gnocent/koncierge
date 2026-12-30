// The channels that an event line says it went to: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';

// The client of the API cannot be read by node: only its error class is named.
const API = "data:text/javascript,export class ApiError extends Error {}";
const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    if (specifier === './api' && context.parentURL?.endsWith('/lib/alerts.ts')) return { url: API, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { channelsText } = await import('../src/lib/notified.ts');

test('a common channel is named as the screen of the channels names it', () => {
  assert.equal(channelsText({ rule: 'r', channels: [{ kind: 'mail' }, { kind: 'webhook' }] }), 'Destinataires des alertes, Webhook des alertes');
});

test('a team is named by itself, with (mail) for its recipients', () => {
  assert.equal(channelsText({ rule: 'r', channels: [{ kind: 'mail', team: 'Paiement' }, { kind: 'webhook', team: 'Paiement' }] }), 'Paiement (mail), Paiement');
});

test('a channel that is twice in the list is said once', () => {
  assert.equal(channelsText({ rule: 'r', channels: [{ kind: 'webhook' }, { kind: 'webhook' }] }), 'Webhook des alertes');
});
