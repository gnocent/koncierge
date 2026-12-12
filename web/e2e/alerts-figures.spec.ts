import { test, expect } from '@playwright/test';
import { alertFigures } from '../src/lib/alertsFigures';
import type { AlertList, FollowedAlert } from '../src/lib/api';

// v34 E1.4: the figures of the band of the alerts, outside the browser (pure function, the instant is given).
const NOW = 1_000_000;
const alert = (id: string, status?: string): FollowedAlert => ({ id, severity: 'warn', ...(status ? { episode: { id: 1, status } } : {}) }) as unknown as FollowedAlert;
const list = (o: Record<string, unknown> = {}): AlertList => ({ items: [], silences: [], channels: [], min_duration_ms: 0, channel_settings: [], public_url: '', ...o }) as AlertList;

test.describe('the figures of the alerts band', () => {
  test('nothing served: all at zero', () => {
    const zero = { running: 0, notSeen: 0, taken: 0, silenced: 0, failingChannels: 0 };
    expect(alertFigures(null, NOW)).toEqual(zero);
    expect(alertFigures(list({ items: null, silences: null, channel_settings: null }), NOW)).toEqual(zero);
  });
  test('a problem that has not lasted is no alert; the others are counted by status', () => {
    const f = alertFigures(list({ items: [alert('a'), alert('b', 'not_seen'), alert('c', 'not_seen'), alert('d', 'seen'), alert('e', 'taken')] }), NOW);
    expect(f).toMatchObject({ running: 4, notSeen: 2, taken: 1 });
  });
  test('a silence counts until its end, not after', () => {
    const s = (until: number) => ({ id: until, cluster: 'c', until, author: 'x', created: 0 });
    expect(alertFigures(list({ silences: [s(NOW + 1), s(NOW), s(NOW - 1)] }), NOW).silenced).toBe(1);
  });
  test('a channel counts when it fails', () => {
    const ch = (failing?: object) => ({ channel: 'x', failing });
    const f = alertFigures(list({ channel_settings: [ch(), ch({ since: 1, reason: 'dns', not_reached: 2 }), ch({ since: 2, reason: 'tls', not_reached: 0 })] }), NOW);
    expect(f.failingChannels).toBe(2);
  });
});
