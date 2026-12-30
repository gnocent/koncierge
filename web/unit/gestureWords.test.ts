// The name of a gesture: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { gestureWords } from '../src/lib/gestureWords.ts';
import { rowsOfEntries } from '../src/pages/audit/rows.ts';

const known: Record<string, string> = { 'journal.action.topic.delete': 'Topic deleted', 'event.group_deleted': 'Consumer group deleted' };
const tk = ((k: string, p?: { name?: string }, f?: string) => known[k] ?? (k.startsWith('audit.entry.outcome.') ? `${p!.name} (${k.slice('audit.entry.outcome.'.length)})` : (f ?? k))) as never;

test('a gesture that failed, ended in part or only began has a name and says so, never its code', () => {
  for (const issue of ['failed', 'partial', 'started']) assert.equal(gestureWords(`action.${issue}.topic.delete`, tk), `Topic deleted (${issue})`);
  assert.equal(gestureWords('action.topic.delete', tk), 'Topic deleted');
});

test('a gesture that ended in part is a failure in the table', () => {
  const words = { t: (k: string) => k, tn: (k: string) => k, tk, when: String, cluster: String, said: String, change: () => ({ by: '', what: '' }) } as never;
  assert.equal(rowsOfEntries([{ id: 1, ts: 1, actor: 'a', action: 'action.partial.topic.delete' }], () => false, words)[0].nature, 'failed');
});

test('an election of the leaders says when it was a balance or a removal, and how it ended', () => {
  const named = ((k: string, p?: { name?: string }, f?: string) => (k.startsWith('journal.action.placement.') ? k.slice('journal.action.placement.'.length) : tk(k as never, p as never, f as never))) as never;
  assert.equal(gestureWords('action.placement.leaders', named, {}), 'leaders');
  assert.equal(gestureWords('action.placement.leaders', named, { after: { leader_spread: {} } }), 'leadersBalance');
  assert.equal(gestureWords('action.failed.placement.leaders', named, { away: [2] }), 'leadersAway (failed)');
});

test('an answer without details says which election it was', () => {
  const named = ((k: string, p?: { name?: string }, f?: string) => (k.startsWith('journal.action.placement.') ? k.slice('journal.action.placement.'.length) : (f ?? k))) as never;
  assert.equal(gestureWords('action.placement.leaders', named, { leaders: 'balance' }), 'leadersBalance');
  assert.equal(gestureWords('action.placement.leaders', named, { leaders: 'away' }), 'leadersAway');
});

test('a change seen on the cluster has the words of its event, never its code', () => {
  assert.equal(gestureWords('group_deleted', tk), 'Consumer group deleted');
});

test('a failed or partial gesture with no answer says so', () => {
  assert.equal(gestureWords('action.failed.topic.delete', tk, { unsure: true }), 'Topic deleted (unknown)');
  assert.equal(gestureWords('action.partial.topic.delete', tk, { state: 'unknown' }), 'Topic deleted (unknown)');
  assert.equal(gestureWords('action.topic.delete', tk, { unsure: true }), 'Topic deleted');
  assert.equal(gestureWords('action.failed.topic.delete', tk, { unsure: false }), 'Topic deleted (failed)');
});
