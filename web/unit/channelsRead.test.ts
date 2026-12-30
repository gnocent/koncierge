// What the screen of the channels makes of its readings: each line of the table of the states, the teams, the days.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { AlertList } from '../src/lib/api/alerts.ts';
import type { MessagesOutgoing, OutgoingChannel } from '../src/lib/api/compose.ts';
import type { TeamOwnership } from '../src/lib/api/flow.ts';
import { read } from '../src/pages/alerts/channels/read.ts';

const at = new Date(2026, 11, 24, 12).getTime();
const day = (ago: number) => new Date(2026, 11, 24 - ago).getTime();
const setting = (channel: string, team?: string) => ({ channel, kind: 'mail' as const, team, destination: 'x@example.org', min_severity: 'info' as const, reminder_ms: 0, type: 'generic' as const, max_per_hour: 0, header_names: null });
const list = (...ids: [string, string?][]) => ({ items: [], channel_settings: ids.map(([c, t]) => setting(c, t)), public_url: '', min_duration_ms: 120_000 }) as unknown as AlertList;
const sends = (more: Partial<OutgoingChannel> = {}): OutgoingChannel => ({ id: 'mail', kind: 'mail', sent: 0, held: 0, state: 'ok', days: [], ...more });
const out = (channels: OutgoingChannel[], more: Partial<MessagesOutgoing> = {}): MessagesOutgoing => ({ channels, mails: [], reserved: false, scope: { clusters: 2, all: true }, counted_since: day(100), ...more });
const one = (more: Partial<OutgoingChannel>) => read({ list: list(['mail']), out: out([sends(more)]), teams: [], at }).channels[0];
const failing = { since: day(1), reason: 'smtp', tries: 6, max: 30, next: at };
const givenUp = { since: day(2), reason: 'smtp', max: 30 };

test('each line of the table of the states', () => {
  const cases: [Partial<OutgoingChannel>, string, string][] = [
    [{ failing, refused: 1 }, 'failing', 'bad'],
    [{ failing: givenUp, state: 'given_up' }, 'given_up', 'bad'],
    [{ failing: givenUp, state: 'given_up', sent: 1, last: day(3) }, 'given_up', 'bad'],
    [{ failing: givenUp, state: 'given_up', sent: 1, last: day(1) }, 'restarted', 'warn'],
    [{ refused: 1, unsure: 1 }, 'mail_refused', 'warn'],
    [{ sent: 2, last: day(2), last_trial: { at: day(1), ok: false, duration_ms: 3 } }, 'trial_refused', 'warn'],
    [{ unsure: 1, sent: 1, last: day(1) }, 'unsure', 'warn'],
    [{ state: 'sending' }, 'sending', 'mute'],
    [{}, 'idle', 'mute'],
    [{ last_trial: { at: day(1), ok: true, duration_ms: 3 } }, 'tried', 'ok'],
    [{ sent: 2, last: day(0), last_trial: { at: day(1), ok: false, duration_ms: 3 } }, 'sent', 'ok'],
  ];
  for (const [more, kind, tone] of cases) assert.deepEqual([one(more).kind, one(more).tone], [kind, tone], JSON.stringify(more));
});

test('what waits and what is given up stay two numbers', () => {
  const c = one({ failing, undelivered: { waiting: 4, given_up: 2 } });
  assert.deepEqual([c.waiting, c.givenUp], [4, 2]);
});

test('sends not read are grey, never zero sent nor green', () => {
  for (const o of [null, out([sends({ sent: 3 })], { scope: { clusters: 0, all: false } })]) {
    const c = read({ list: list(['mail']), out: o, teams: null, at }).channels[0];
    assert.deepEqual([c.kind, c.tone, c.days, c.alerts], ['unread', 'mute', null, null]);
  }
});

test('a team without a channel, the channels removed, the order', () => {
  const teams = [{ name: 'A', channels: ['mail'] }, { name: 'B' }] as unknown as TeamOwnership[];
  const f = read({ list: list(['mail'], ['team:A:mail', 'A'], ['team:C:mail', 'C']), out: out([sends(), sends({ id: 'team:C:mail', failing }), sends({ id: 'gone', gone: true })]), teams, at });
  assert.deepEqual(f.channels.map((c) => c.id), ['team:C:mail', 'mail', 'team:A:mail']);
  assert.deepEqual(f.bare?.map((t) => t.name), ['B']);
  assert.equal(f.channels[2].owned?.name, 'A');
  assert.equal(read({ list: list(), out: null, teams: null, at }).bare, null);
});

test('the days: red from the failure on, not counted before the count', () => {
  const f = read({ list: list(['mail']), out: out([sends({ days: [[day(0), 3], [day(4), 2]], failing: { ...failing, since: day(2) + 3_600_000 } })], { counted_since: day(4) }), teams: [], at });
  assert.deepEqual(f.channels[0].days?.map((d) => d.sent), [null, null, 2, 0, 0, 0, 3]);
  assert.deepEqual(f.channels[0].days?.map((d) => d.failing), [false, false, false, false, true, true, true]);
  assert.equal(f.countedSince, day(4));
});

test('the alerts going on, and the last one received', () => {
  const l = { ...list(['mail']), items: [{ severity: 'severe' }, { severity: 'warn', gone: 1 }] } as unknown as AlertList;
  const f = read({ list: l, out: out([sends({ last_title: 'new' })]), teams: [], at });
  assert.deepEqual([f.open.severe.length, f.open.warn.length], [1, 0]);
  assert.equal(f.channels[0].lastReceived, 'new');
});

test('a channel that sends again keeps the amber state whatever it gave up, messages included', () => {
  const c = one({ failing: givenUp, state: 'given_up', sent: 1, last: day(1), lost: 1 });
  assert.deepEqual([c.kind, c.tone, c.lost], ['restarted', 'warn', 1]);
});
