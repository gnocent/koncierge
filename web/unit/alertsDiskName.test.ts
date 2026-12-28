// A disk is named by where it is, not by the kind of its alert: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { AlertEpisode } from '../src/lib/api/alerts';
import { plain, words } from './alertsWords.ts';

const { nameOf } = await import('../src/pages/alerts/past/rows.ts');

const episode = (more: object) => ({ kind: 'log_dir_offline', alert: 'log_dir_offline:1', total: 1, object: { kind: 'cluster', n: 1 }, ...more }) as unknown as AlertEpisode;
const said = (more: object) => plain(nameOf(episode(more), words));

test('the broker and the directory, or the host and the mount point', () => {
  assert.equal(said({ subject: '1' }), 'broker 1');
  assert.equal(said({ subject: '1', items: ['/data/d2'] }), 'broker 1, /data/d2');
  assert.equal(said({ kind: 'host_disk_full', measures: [{ name: 'kafka-a:/data', what: 'used', value: 0.9, unit: 'ratio' }] }), 'kafka-a:/data');
});
