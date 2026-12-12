import { test, expect } from '@playwright/test';
import { channelSendsOf, SEND_DAYS } from '../src/lib/channelSends';

// v34 E1.34: the bars « alerts sent per day » of a channel, outside the browser (pure function, no clock).
const d = (sent: number, failing = false) => ({ sent, failing });

test.describe('the bars of the sends of a channel', () => {
  test('seven bars, the height relative to the highest day, zero included', () => {
    const c = channelSendsOf([d(0), d(2), d(4), d(0), d(1), d(3), d(4)]);
    expect(SEND_DAYS).toBe(7);
    expect(c.bars).toHaveLength(7);
    expect(c.bars.map((b) => b.height)).toEqual([0, 50, 100, 0, 25, 75, 100]);
    expect(c.bars.map((b) => b.ago)).toEqual([6, 5, 4, 3, 2, 1, 0]);
    expect(c).toMatchObject({ total: 14, max: 4, anyFailing: false });
  });
  test('a day covered by a failure is marked, even with nothing sent', () => {
    const c = channelSendsOf([d(0), d(0), d(0), d(0), d(0, true), d(3, true), d(0, true)]);
    expect(c.bars.map((b) => b.failing)).toEqual([false, false, false, false, true, true, true]);
    expect(c.bars[6]).toMatchObject({ sent: 0, height: 0, failing: true });
    expect(c.anyFailing).toBe(true);
  });
  test('nothing sent in the 7 days: all bars flat, no division by zero', () => {
    const c = channelSendsOf(Array.from({ length: 7 }, () => d(0)));
    expect(c.bars.every((b) => b.height === 0)).toBe(true);
    expect(c).toMatchObject({ total: 0, max: 0, anyFailing: false });
  });
  test('no list, or a short one: padded with empty days at the old end', () => {
    expect(channelSendsOf(undefined).bars).toHaveLength(7);
    const c = channelSendsOf([d(2), d(1, true)]);
    expect(c.bars.map((b) => b.sent)).toEqual([0, 0, 0, 0, 0, 2, 1]);
    expect(c.bars[6]).toMatchObject({ ago: 0, failing: true, height: 50 });
  });
});
