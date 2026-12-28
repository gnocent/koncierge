import test from 'node:test';
import assert from 'node:assert/strict';
import { canStop, lossLines } from '../src/pages/place/board/loss.ts';
import type { DomainExposure } from '../src/lib/api/home.ts';

const words = {
  t: (k: string, v?: Record<string, string | number>) => `${k}${v ? ` ${Object.values(v).join('/')}` : ''}`,
  tn: (k: string, n: number) => `${k} ${n}`,
};
const stop = (more: Partial<DomainExposure> = {}): DomainExposure => ({
  scope: 'broker', name: '1', brokers: [1], offline: 3, under_min_isr: 2, offline_added: 0, under_min_isr_added: 0,
  under_replicated: 0, leaders_moved: 7, takers: [], topics_total: 0, ...more,
});
const said = (e: DomainExposure | undefined, exposed = 0) => lossLines({ scope: 'broker', e, exposed, words }).map((l) => [l.id, l.tone, l.text]);

test('what the stop adds, not what is lost already', () => {
  assert.deepEqual(said(stop()), [['read', 'ok', 'pb.loss.readable'], ['write', 'ok', 'pb.loss.writable'], ['leaders', '', 'pb.loss.leaders 7']]);
  assert.deepEqual(said(stop({ offline_added: 4, under_min_isr_added: 5 })).slice(0, 2), [['read', 'bad', 'pb.loss.offline 4'], ['write', 'bad', 'pb.loss.readOnly 5']]);
});

test('not read is a dash, never 0', () => {
  assert.deepEqual(said(undefined), [['read', '', 'pb.loss.read'], ['write', '', 'pb.loss.write'], ['leaders', '', 'pb.loss.elect']]);
});

test('the quorum is said when a voter is lost, the exposed topics when there are some', () => {
  assert.equal(said(stop({ quorum: { voters: 3, kept: 3, need: 2 } })).length, 3);
  assert.deepEqual(said(stop({ quorum: { voters: 3, kept: 2, need: 2 } })).at(-1), ['quorum', 'ok', 'pb.loss.quorum 2']);
  assert.deepEqual(said(stop({ quorum: { voters: 3, kept: 1, need: 2 } })).at(-1), ['quorum', 'bad', 'pb.loss.quorum 1']);
  assert.deepEqual(said(stop(), 2).at(-1), ['exposed', 'warn', 'issue.exposed_broker 2']);
});

test('one answer to « can it stop? »: the partitions, the quorum, what is not read', () => {
  assert.equal(canStop(undefined), 'unknown');
  assert.equal(canStop(stop()), 'yes');
  assert.equal(canStop(stop({ offline_added: 1 })), 'no');
  assert.equal(canStop(stop({ quorum: { voters: 3, kept: 1, need: 2 } })), 'no');
  assert.equal(canStop(stop({ quorum: { voters: 3, kept: 0, need: 2, unknown: 3 } })), 'unknown');
  assert.equal(canStop(stop({ min_unknown: 2 })), 'unknown');
});

test('dedicated controllers of unknown place are not a lost quorum', () => {
  assert.deepEqual(said(stop({ quorum: { voters: 3, kept: 0, need: 2, unknown: 3 } })).at(-1), ['quorum', '', 'pb.loss.quorumUnknown 3']);
});

test('lost already is said, and a minimum not read is not « writable »', () => {
  assert.deepEqual(said(stop({ offline_before: 12 })).slice(0, 2), [['read', 'warn', 'pb.loss.noMore 12'], ['leaders', '', 'pb.loss.leaders 7']]);
  assert.deepEqual(said(stop({ min_unknown: 2 }))[1], ['write', '', 'pb.loss.writeUnknown 2']);
});

test('a quorum or topics not read are said in a line, and are not a yes', () => {
  assert.equal(canStop(stop({ quorum_unread: true })), 'unknown');
  assert.equal(canStop(stop({ topics_unread: 3 })), 'unknown');
  assert.deepEqual(said(stop({ quorum_unread: true })).at(-1), ['quorum', '', 'pb.loss.quorumUnread']);
  assert.deepEqual(said(stop({ topics_unread: 3 })), [['read', '', 'pb.loss.read'], ['write', '', 'pb.loss.write'], ['leaders', '', 'pb.loss.leaders 7'], ['unread', '', 'pb.loss.topicsUnread 3']]);
});

test('a broker of the place that is not read: no « safe », in the lines as in the advice', () => {
  assert.equal(canStop(stop(), 1), 'unknown');
  assert.equal(canStop(stop({ offline_added: 1 }), 1), 'no');
  const of = (e: DomainExposure) => lossLines({ scope: 'broker', e, exposed: 0, unread: 1, words }).map((l) => [l.id, l.tone, l.text]);
  assert.deepEqual(of(stop()), [['read', '', 'pb.loss.read'], ['write', '', 'pb.loss.write'], ['leaders', '', 'pb.loss.leaders 7'], ['stale', '', 'pb.brokersUnread 1']]);
  assert.deepEqual(of(stop({ offline_before: 12 }))[0], ['read', 'warn', 'pb.loss.already 12']);
});
