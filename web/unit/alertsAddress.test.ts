// The address of the alerts going on and of their history, and what it keeps: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { FollowedAlert } from '../src/lib/api/alerts';
import { found, readAddress, shows, silenceAsked, translate } from '../src/pages/alerts/address.ts';

const read = (q: string) => readAddress(new URLSearchParams(q));

test('a bare address: the alerts going on, drawn, nothing chosen', () => {
  assert.deepEqual(read(''), { view: 'now', table: false, status: 'all', q: '' });
});

test('what the address keeps, and what it does not understand', () => {
  assert.deepEqual(read('as=table&a=12&sev=severe&obj=group&status=untaken&q= eta '), { view: 'now', table: true, alert: 12, sev: 'severe', obj: 'group', status: 'untaken', q: 'eta' });
  assert.deepEqual(read('a=x&sev=low&obj=disk&status=closed&as=cards&view=rules'), { view: 'now', table: false, status: 'all', q: '' });
});

test('the status and the period are each for one of the two screens', () => {
  assert.equal(read('view=history&status=taken').status, 'all');
  assert.equal(read('view=history&since=visit').since, 'visit');
  assert.deepEqual(read('view=history&from=10&to=20').range, { from: 10, to: 20 });
  assert.equal(read('view=history&from=20&to=10').range, undefined);
  assert.equal(read('since=visit&from=10&to=20').since, undefined);
  assert.equal(read('since=visit&from=10&to=20').range, undefined);
});

test('a silence prepared elsewhere, the former address on the rules included', () => {
  assert.equal(silenceAsked(new URLSearchParams('silence=eta')), null);
  assert.deepEqual(silenceAsked(new URLSearchParams('silence=cluster&minutes=240&reason=upgrade')), { minutes: 240, reason: 'upgrade' });
  assert.deepEqual(silenceAsked(new URLSearchParams('silence=cluster&minutes=-1')), { reason: '' });
  assert.deepEqual(translate(new URLSearchParams('view=rules&silence=cluster')), { view: null });
  assert.equal(translate(new URLSearchParams('view=rules')), null);
});

const alert = (more: object = {}): FollowedAlert => ({ cluster: 'c', id: 'growing_lag', kind: 'growing_lag', severity: 'warn', total: 2, since: 0, items: ['eta-predictor', 'audit'], episode: { id: 12 } as FollowedAlert['episode'], ...more });
const objectOf = () => 'group' as const;

test('the search reads the objects, the subject, the name of the rule and the number', () => {
  assert.ok(found('ETA', alert()));
  assert.ok(found('disk', alert({ items: undefined, subject: 'disk-3' })));
  assert.ok(found('retard', alert(), ['Retard archivage']));
  assert.ok(found('a-12', alert()));
  assert.ok(!found('a-1', alert()));
  assert.ok(!found('payments', alert()));
});

test('severity, object and search together', () => {
  assert.ok(shows(alert(), read('sev=watch&obj=group&q=audit'), objectOf));
  assert.ok(!shows(alert(), read('sev=severe'), objectOf));
  assert.ok(!shows(alert(), read('obj=topic'), objectOf));
  // A type that says nothing of its object: what it lists does, as its row.
  const silent = alert({ kind: 'agent_silent', object: { kind: 'cluster', n: 1 }, items: ['3'], total: 1 });
  assert.ok(shows(silent, read('obj=broker'), () => undefined));
  assert.ok(!shows(silent, read('obj=group'), () => undefined));
});

test('untaken: it has lasted, it is still there, and nobody answers for it', () => {
  const a = read('status=untaken');
  assert.ok(shows(alert(), a, objectOf));
  for (const no of [{ episode: undefined }, { gone: 1 }, { silenced: true }, { expected: { operation: 1 } }, { episode: { id: 1, taken: { by: 'x', at: 0 } } }]) assert.ok(!shows(alert(no), a, objectOf));
  assert.ok(shows(alert({ episode: { id: 1, status: 'seen' } }), read('status=seen'), objectOf));
  assert.ok(!shows(alert({ episode: { id: 1, status: 'seen' } }), read('status=taken'), objectOf));
});

test('a silence prepared for one object fills it', () => {
  assert.deepEqual(silenceAsked(new URLSearchParams('silence=cluster&object=g')), { reason: '', object: 'g' });
});

test('what was read for another cluster is not shown', async () => {
  await import('./alertsWords.ts');
  const { ofCluster } = await import('../src/lib/alerts.ts');
  const held = { cluster: 'a', value: 1 };
  assert.deepEqual([ofCluster(held, 'a'), ofCluster(held, 'b'), ofCluster(null, 'a')], [1, null, null]);
});

test('the alerts of one object: a consumer group listed by its exact name', () => {
  assert.ok(shows(alert(), read('on=topic:orders,group:audit'), objectOf));
  assert.ok(!shows(alert(), read('on=group:aud'), objectOf));
  assert.equal(read('on=disk').on, undefined);
});
