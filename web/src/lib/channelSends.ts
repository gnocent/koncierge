// The bars « alerts sent per day » of a channel (v34, AL-12, NV-2): the 7 days the list of the alerts serves (`channel_settings[].days`, the oldest
// first), ready to draw. Pure, no clock: the days are already cut by the server. It imports only types (the words come from the component).
import type { ChannelDay } from './api';

/** The days of the bars. */
export const SEND_DAYS = 7;

export interface SendBar {
  /** Days before the last one: 0 is the last 24 h. */
  ago: number;
  sent: number;
  /** A failure still going on covers this day. */
  failing: boolean;
  /** Height in % of the highest day; 0 for a day with nothing sent (the bar is then a mere baseline). */
  height: number;
}

export interface ChannelSends {
  bars: SendBar[];
  total: number;
  max: number;
  /** One day at least is covered by a failure. */
  anyFailing: boolean;
}

/** The 7 bars; a missing list (an older server) or a short one is padded at the old end with empty days. */
export function channelSendsOf(days: ChannelDay[] | undefined | null): ChannelSends {
  const got = (days ?? []).slice(-SEND_DAYS);
  const all: ChannelDay[] = [...Array.from({ length: SEND_DAYS - got.length }, () => ({ sent: 0, failing: false })), ...got];
  const max = Math.max(0, ...all.map((d) => d.sent));
  const bars = all.map((d, i) => ({
    ago: SEND_DAYS - 1 - i,
    sent: d.sent,
    failing: d.failing,
    height: max > 0 ? (d.sent / max) * 100 : 0,
  }));
  return { bars, total: bars.reduce((n, b) => n + b.sent, 0), max, anyFailing: bars.some((b) => b.failing) };
}
