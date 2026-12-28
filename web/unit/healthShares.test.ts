import assert from 'node:assert/strict';
import { readdirSync, readFileSync } from 'node:fs';
import { test } from 'node:test';

const root = new URL('../src/pages/health/', import.meta.url);
const sources = readdirSync(root, { recursive: true, encoding: 'utf8' })
  .filter((f) => /\.(ts|svelte)$/.test(f))
  .map((f) => [f, readFileSync(new URL(f, root), 'utf8')]);
const source = (name: string) => sources.find(([f]) => f === name)![1];

test('a share is never rounded before the common rule: 99.6 % of a disk is not « 100 % »', () => {
  const rounded = sources.flatMap(([f, text]) => text.split('\n').filter((l) => /pct\((Math\.abs\()?Math\.round|`\$\{[^`]*pct\(Math\.round/.test(l)).map((l) => `${f}: ${l.trim()}`));
  assert.deepEqual(rounded, []);
});

test('the frieze of a past date is given the real hour, so that its axis ends on that date', () => {
  for (const f of ['broker/Broker.svelte', 'machine/Machine.svelte']) {
    assert.match(source(f), /<Lanes [^\n]*now=\{Date\.now\(\)\}/, f);
  }
});

test('at a past date the foot of a broker still offers its photo', () => {
  const view = readFileSync(new URL('../src/components/BrokerView.svelte', import.meta.url), 'utf8');
  assert.match(view, /\{:else if broker\}\s*<PhotoButton [^\n]*testid="broker-photo"/);
});

test('a broker whose reading failed says so and offers to try again, instead of « Chargement » for ever', () => {
  const view = readFileSync(new URL('../src/components/BrokerView.svelte', import.meta.url), 'utf8');
  assert.match(view, /\{:else if poll\.status === 'failed' && !broker\}\s*<p [^\n]*role="alert"[^\n]*poll\.message[^\n]*act\.retry/);
});

test('a first reading that half failed is said: no green verdict, no advice, a retry', () => {
  assert.match(source('broker/read.ts'), /unread: !last && read\.some\(readingFailed\)/);
  const screen = source('broker/Broker.svelte');
  assert.match(screen, /blind\(fit\.verdict, staleWords \?\? unreadWords\)/);
  assert.match(screen, /if \(unreadWords !== undefined\) return t\('hbroker\.todo\.unread'\)/);
  assert.match(screen, /data-testid="broker-health-unread"/);
});
