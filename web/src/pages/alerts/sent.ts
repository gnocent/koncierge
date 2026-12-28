// What became of the sending of an alert, in one line, and when it is repeated. Pure: the words are given, no Svelte, no DOM, no clock.
import type { ChannelSetting, FollowedAlert } from '../../lib/api/alerts';
import { channelLabel, hears } from '../../lib/alerts.ts';
import type { t } from '../../lib/i18n';
import { timeSaid, type Words } from './now/top.ts';

export interface Sent {
  text: string;
  tone: 'ok' | 'fail' | 'skip' | 'wait';
  /** The soonest reminder, while nobody has taken the alert; none when no channel repeats it. */
  next?: { at: number; channel: string };
}

type Key = Parameters<typeof t>[0];

export function sentSaid(a: FollowedAlert, channels: ChannelSetting[], now: number, { t }: Words): Sent {
  const deliveries = a.episode?.deliveries ?? [];
  const told = deliveries.filter((d) => d.first > 0);
  const failed = deliveries.filter((d) => d.error && !d.first);
  const names = (l: { channel: string }[]) => l.map((d) => channelLabel(d.channel)).join(', ');
  let next: Sent['next'];
  if (!a.episode?.taken) for (const d of deliveries) if (d.next_reminder && (!next || d.next_reminder < next.at)) next = { at: d.next_reminder, channel: channelLabel(d.channel) };
  const said = (text: string, tone: Sent['tone']): Sent => ({ text, tone, ...(next ? { next } : {}) });

  // A reminder or a worsening that failed, on a channel the first sending reached.
  const [broken] = told.filter((d) => d.error);
  if (broken) {
    const then = broken.next_try ? t('anow.sent.retry', { time: timeSaid(broken.next_try, now) }) : t('anow.sent.dropped');
    return said(t('anow.sent.lastFailed', { channels: names(told), failed: channelLabel(broken.channel), why: t(`al.reason.${broken.error}` as Key), then }), 'fail');
  }
  if (told.length) return failed.length ? said(t('anow.sent.only', { channels: names(told) }), 'fail') : said(names(told), 'ok');
  if (failed.length) {
    const [d] = failed;
    const then = d.next_try ? t('anow.sent.retry', { time: timeSaid(d.next_try, now) }) : t('anow.sent.dropped');
    return said(t('anow.sent.failed', { why: t(`al.reason.${d.error}` as Key), then }), 'fail');
  }
  if (a.silenced) return said(t('anow.sent.silenced'), 'skip');
  if (a.expected) return said(t('anow.sent.expected'), 'skip');
  if (a.link && !a.link.ended && a.link.held.length) return said(t('anow.sent.held'), 'skip');
  // A channel of a team is told only of what is its own: it says nothing of the others.
  const general = channels.filter((c) => !c.channel.startsWith('team:'));
  if (!general.length) return said(t('anow.sent.noChannel'), 'skip');
  const heard = general.filter((c) => hears(c.min_severity, a.severity));
  if (!heard.length) return said(t('anow.sent.below'), 'skip');
  const capped = heard.find((c) => c.capped);
  if (capped?.capped) return said(t('anow.sent.capped', { time: timeSaid(capped.capped.until, now) }), 'wait');
  return said(t('anow.sent.waiting'), 'wait');
}

export interface ChannelSaid {
  channel: string;
  name: string;
  tone: 'ok' | 'fail' | 'wait';
  text: string;
}

/** The channels of the cluster, those of a team only when they fail; `quiet` is said only when nothing at all is held or failing. */
export function sendings(channels: ChannelSetting[], now: number, { t, tn }: Words): { channels: ChannelSaid[]; quiet?: string } {
  const bad = (c: ChannelSetting) => !!(c.failing || c.failing_closed || c.capped);
  const shown = channels.filter((c) => !c.channel.startsWith('team:') || bad(c));
  if (!shown.length) return { channels: [{ channel: 'none', name: '', tone: 'fail', text: t('anow.send.none') }] };
  const list = shown.map((c): ChannelSaid => {
    const texts: string[] = [];
    if (c.failing) {
      texts.push(t('anow.send.failing', { time: timeSaid(c.failing.since, now), why: t(`al.reason.${c.failing.reason || 'other'}` as Key) }));
      if (c.failing.not_reached) texts.push(tn('anow.tile.missed', c.failing.not_reached));
    }
    if (c.failing_closed) texts.push(tn('anow.tile.missedClosed', c.failing_closed.n));
    if (c.capped) texts.push(t('anow.send.capped', { n: c.capped.n, time: timeSaid(c.capped.until, now) }));
    const tone = c.failing || c.failing_closed ? 'fail' : c.capped ? 'wait' : 'ok';
    return { channel: c.channel, name: channelLabel(c.channel), tone, text: texts.join(', ') };
  });
  return { channels: list, ...(shown.some(bad) ? {} : { quiet: t('anow.todo.quiet') }) };
}
